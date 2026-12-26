import { t as translate } from '../i18n';
import { lazy, Suspense, useEffect, useState } from 'react';
import { Button, Result, Skeleton, Space } from 'antd';
import {
  Navigate,
  Outlet,
  Route,
  createBrowserRouter,
  createRoutesFromElements,
  useLocation,
  useRouteError,
} from 'react-router-dom';
import { me } from '../api/auth';
import { APIError } from '../api/client';
import { useAuth } from '../stores/auth';
import MainLayout from '../layouts/MainLayout';
import { RouteLoadingFallback } from '../components/TopProgressBar';
import RouteNotFound from './RouteNotFound';

import { LAYOUT, SPACING } from '../styles/tokens';
const Dashboard = lazy(() => import('../pages/dashboard'));
const SecurityPage = lazy(() => import('../pages/security'));
const WAFPage = lazy(() => import('../pages/waf'));
const SiteMonitorPage = lazy(() => import('../pages/sitemonitor'));
const FilePage = lazy(() => import('../pages/file'));
const TerminalPage = lazy(() => import('../pages/terminal'));
const WebsitePage = lazy(() => import('../pages/website'));
const DomainsPage = lazy(() => import('../pages/domains'));
const DatabasePage = lazy(() => import('../pages/database'));
const DockerPage = lazy(() => import('../pages/docker'));
const CronPage = lazy(() => import('../pages/cron'));
const OpLogPage = lazy(() => import('../pages/oplog'));
const SettingsPage = lazy(() => import('../pages/settings'));
const ToolsPage = lazy(() => import('../pages/tools'));
const AppStorePage = lazy(() => import('../pages/apps'));
const NodesCenterPage = lazy(() => import('../pages/nodes'));
const PluginPage = lazy(() => import('../plugins/PluginPage'));

function OpenLoginPage() {
  useEffect(() => {
    window.location.reload();
  }, []);
  return <Skeleton active />;
}

function RequireAuth() {
  const { user, ready, setUser } = useAuth();
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const location = useLocation();
  useEffect(() => {
    if (ready) return;
    let live = true;
    void me()
      .then((user) => {
        if (live) setUser(user);
      })
      .catch((e) => {
        if (!live) return;
        if (e instanceof APIError && e.code === 1002) setUser(null);
        else
          setError(
            e instanceof Error ? e.message : translate('ui.connection_failed'),
          );
      });
    return () => {
      live = false;
    };
  }, [ready, setUser, attempt]);
  if (error)
    return (
      <Result
        status="error"
        title={translate('ui.could_not_connect_panel')}
        subTitle={error}
        extra={
          <Button
            onClick={() => {
              setError('');
              setAttempt(attempt + 1);
            }}
          >
            {translate('ui.retry_connection')}
          </Button>
        }
      />
    );
  if (!ready) {
    const isDesktop =
      typeof window !== 'undefined' &&
      window.matchMedia(`(min-width: ${LAYOUT.mobileBreakpoint}px)`).matches;
    return (
      <div
        style={{
          minHeight: '100dvh',
          paddingInlineStart: isDesktop ? LAYOUT.siderWidth : 0,
        }}
      >
        <div style={{ padding: isDesktop ? SPACING.xl : SPACING.lg }}>
          <Skeleton active />
        </div>
      </div>
    );
  }
  return user ? (
    <Outlet />
  ) : (
    <Navigate
      to={`/login?redirect=${encodeURIComponent(location.pathname + location.search + location.hash)}`}
      replace
    />
  );
}
function RouteError() {
  const err = useRouteError();
  const detail =
    err instanceof Error
      ? err.message
      : translate('ui.an_unexpected_error_occurred_while_rendering_this_page');
  return (
    <Result
      status="error"
      title={translate('ui.page_rendering_abnormal')}
      subTitle={detail}
      extra={
        <Space>
          <Button type="primary" onClick={() => window.location.reload()}>
            {translate('ui.refresh_page')}
          </Button>
          <Button onClick={() => window.location.assign('/')}>
            {translate('ui.back_to_home')}
          </Button>
        </Space>
      }
    />
  );
}

export const router = createBrowserRouter(
  createRoutesFromElements(
    <Route errorElement={<RouteError />}>
      <Route path="/login" element={<OpenLoginPage />} />
      <Route element={<RequireAuth />}>
        <Route
          path="nodes/:section?/:engine?"
          element={
            <Suspense fallback={<RouteLoadingFallback />}>
              <NodesCenterPage />
            </Suspense>
          }
        />
        <Route element={<MainLayout />}>
          <Route index element={<Dashboard />} />
          <Route
            path="security/certificates/*"
            element={<Navigate to="/domains/certificates" replace />}
          />
          <Route path="security/:section?/:view?" element={<SecurityPage />} />
          <Route path="waf/:section?" element={<WAFPage />} />
          <Route path="site-monitor/:section?" element={<SiteMonitorPage />} />
          <Route path="files" element={<FilePage />} />
          <Route path="domains/:section?/:view?" element={<DomainsPage />} />
          <Route
            path="websites/:section?/:siteId?/:siteTab?"
            element={<WebsitePage />}
          />
          <Route
            path="databases/:engine?/:section?"
            element={<DatabasePage />}
          />
          <Route
            path="docker/:section?/:view?/:resource?/:detailTab?"
            element={<DockerPage />}
          />
          <Route path="crons/:section?" element={<CronPage />} />
          <Route
            path="deploy"
            element={<Navigate to="/crons/deploy" replace />}
          />
          <Route
            path="oplogs/:section?/:tab?/:source?"
            element={<OpLogPage />}
          />
          <Route path="apps/:section?" element={<AppStorePage />} />
          <Route path="tools/:section?" element={<ToolsPage />} />
          <Route
            path="settings/:section?/:alertTab?"
            element={<SettingsPage />}
          />
          <Route path="terminal/:section?" element={<TerminalPage />} />
          <Route path="plugins" element={<Navigate to="/apps" replace />} />
          <Route path="p/:id/*" element={<PluginPage />} />
          <Route path="*" element={<RouteNotFound />} />
        </Route>
      </Route>
    </Route>,
  ),
);
