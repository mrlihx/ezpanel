import { t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Grid,
  Space,
  Spin,
  Tabs,
  type TabsProps,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { APIError, request } from '../../api/client';
import {
  saveWebsite,
  siteConfig,
  phpVersions,
  runtimeLogs,
  type SiteInput,
} from '../../api/website';
import { LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';
import './SettingsModal.css';
import type { SettingsDialogState } from './projectDialogs';
import ProjectDependencies from './ProjectDependencies';
import ProjectLoad from './ProjectLoad';
import ProjectService from './ProjectService';
import SiteLogs from './SiteLogs';
const errorText = (e: unknown) =>
  e instanceof Error ? e.message : translate('ui.request_failed');
const SiteDomainsPanel = lazy(() => import('./SiteDomainsPanel'));
const SiteDirectoryPanel = lazy(() => import('./SiteDirectoryPanel'));
const SitePhpPanel = lazy(() => import('./SitePhpPanel'));
const SiteRuntimePanel = lazy(() => import('./SiteRuntimePanel'));
const SiteRuntimeLogsPanel = lazy(() => import('./SiteRuntimeLogsPanel'));
const SiteProxyPanel = lazy(() => import('./SiteProxyPanel'));
const SiteWsgiPanel = lazy(() => import('./SiteWsgiPanel'));
const SiteSslPanel = lazy(() => import('./SiteSslPanel'));
const SiteRewritePanel = lazy(() => import('./SiteRewritePanel'));
const SiteRedirectPanel = lazy(() => import('./SiteRedirectPanel'));
const SiteConfigPanel = lazy(() => import('./SiteConfigPanel'));
const SiteSnapshotsPanel = lazy(() => import('./SiteSnapshotsPanel'));
const SiteExtrasPanel = lazy(() => import('./SiteExtrasPanel'));
const SiteTrafficLimitPanel = lazy(() => import('./SiteTrafficLimitPanel'));
const SiteHotlinkPanel = lazy(() => import('./SiteHotlinkPanel'));
const SiteClonePanel = lazy(() => import('./SiteClonePanel'));
const PluginRuntime = lazy(() =>
  import('../../plugins/PluginPage').then(({ PluginRuntime }) => ({
    default: PluginRuntime,
  })),
);
function useSiteSettingsContent({
  id,
  manageable,
  initialTab,
  onChanged,
  site,
  pending,
  setPending,
  sections,
}: SettingsDialogState & {
  id: string;
  manageable: boolean;
  initialTab?: string;
  onChanged: () => void;
  sections: ReadonlyArray<{ key: string; label?: string }>;
}) {
  const screens = Grid.useBreakpoint();
  const [newDomains, setNewDomains] = useState('');
  const { message, modal } = App.useApp();
  const [tab, setTab] = useState(
    sections.find(({ key }) => key === initialTab)?.key ?? sections[0].key,
  );
  const [error, setError] = useState('');
  const [rewrite, setRewrite] = useState<string | undefined>();
  const projectType = site.data?.projectType;
  const [entryModule, runtimeCallable] = (
    projectType === 'python' ? (site.data?.runtimeEntry ?? '') : ''
  ).split(':');
  const runtime =
    site.data?.runtimeVersion &&
    projectType &&
    projectType !== 'php' &&
    projectType !== 'proxy'
      ? projectType
      : undefined;
  const canRewrite =
    site.data?.type === 'static' ||
    (runtime !== undefined && runtime !== 'python');
  const projectLogs = useQuery({
    queryKey: ['project-logs', id],
    queryFn: () => runtimeLogs(id),
    enabled: tab === 'runtime-logs',
  });
  const php = useQuery({
    queryKey: ['website-php-versions'],
    queryFn: phpVersions,
    enabled: tab === 'php',
  });
  const config = useQuery({
    queryKey: ['website-config', id],
    queryFn: ({ signal }) => siteConfig(id, signal),
    enabled: tab === 'config',
  });
  const finish = async () => {
    onChanged();
    await site.refetch();
    if (tab === 'config') await config.refetch();
  };
  const save = async (patch: Partial<SiteInput>) => {
    if (!site.data) return false;
    const {
      name,
      domains,
      type,
      projectType,
      root,
      proxyRoutes,
      phpVersion,
      remark,
      runtimeVersion,
      runtimeEnvironment,
      runtimeLaunch,
      runtimeEntry,
      runtimeCommand,
      runtimePort,
      runtimeHostPort,
      runtimeExposePort,
      runtimeWorkers,
      runtimeThreads,
      runtimeTimeout,
      runtimeFile,
      runtimeAutoStart,
      runtimePackageManager,
      runtimeScript,
      runtimeEnv,
    } = site.data;
    const values: SiteInput = {
      name,
      domains,
      type,
      projectType,
      root,
      proxyRoutes,
      phpVersion,
      remark,
      runtimeVersion,
      runtimeEnvironment,
      runtimeLaunch,
      runtimeEntry,
      runtimeCommand,
      runtimePort,
      runtimeHostPort,
      runtimeExposePort,
      runtimeWorkers,
      runtimeThreads,
      runtimeTimeout,
      runtimeFile,
      runtimeAutoStart,
      runtimePackageManager,
      runtimeScript,
      runtimeEnv,
      ...patch,
    };
    if (values.type === 'proxy') {
      if (!runtime) values.root = '';
      values.phpVersion = '';
    }
    setPending(true);
    setError('');
    try {
      await saveWebsite(id, values);
      void message.success(translate('ui.site_configuration_saved'));
      await finish();
      return true;
    } catch (e) {
      if (e instanceof APIError && e.status === 409) {
        void message.warning(errorText(e));
      } else if (patch.applyRuntimePort) {
        void message.error(errorText(e));
      } else {
        setError(errorText(e));
      }
      return false;
    } finally {
      setPending(false);
    }
  };
  const apply = async (action: () => Promise<unknown>) => {
    setPending(true);
    setError('');
    try {
      await action();
      await finish();
      void message.success(translate('ui.configure_saved'));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setPending(false);
    }
  };
  return {
    apply,
    canRewrite,
    config,
    entryModule,
    error,
    finish,
    id,
    manageable,
    modal,
    newDomains,
    pending,
    php,
    projectLogs,
    projectType,
    rewrite,
    runtime,
    runtimeCallable,
    save,
    screens,
    setError,
    setNewDomains,
    setPending,
    setRewrite,
    setTab,
    site,
    tab,
  };
}
export type SiteSettingsState = ReturnType<typeof useSiteSettingsContent>;
export default function SiteSettingsContent(
  props: Parameters<typeof useSiteSettingsContent>[0],
) {
  const {
    apply,
    canRewrite,
    config,
    entryModule,
    error,
    finish,
    id,
    manageable,
    modal,
    newDomains,
    pending,
    php,
    projectLogs,
    projectType,
    rewrite,
    runtime,
    runtimeCallable,
    save,
    screens,
    setError,
    setNewDomains,
    setPending,
    setRewrite,
    setTab,
    site,
    tab,
  } = useSiteSettingsContent(props);
  const { sections, initialTab } = props;
  const loadedSite = site.data;
  const navigate = useNavigate();
  const pluginActions = useQuery({
    queryKey: ['plugins', 'site-actions', id],
    enabled: !!loadedSite,
    queryFn: ({ signal }) =>
      request<
        { pluginId: string; title: string; version: string; embed: boolean }[]
      >(`/api/plugins/site-actions/${encodeURIComponent(id)}`, {
        signal,
        silentError: true,
      }),
  });
  const launchActions = pluginActions.data?.filter((action) => !action.embed);
  const panels: NonNullable<TabsProps['items']> = loadedSite
    ? [
        {
          key: 'domains',
          label: translate('ui.domain_name'),
          children: (
            <Suspense fallback={<Spin />}>
              <SiteDomainsPanel
                manageable={manageable}
                modal={modal}
                newDomains={newDomains}
                pending={pending}
                runtime={runtime}
                save={save}
                setNewDomains={setNewDomains}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        {
          key: 'directory',
          label: translate('ui.contents_2'),
          children: (
            <Suspense fallback={<Spin />}>
              <SiteDirectoryPanel
                manageable={manageable}
                pending={pending}
                runtime={runtime}
                save={save}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        {
          key: 'php',
          label: 'PHP',
          disabled: loadedSite.type !== 'static',
          children: (
            <Suspense fallback={<Spin />}>
              <SitePhpPanel
                manageable={manageable}
                pending={pending}
                php={php}
                save={save}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        ...(runtime
          ? [
              {
                key: 'runtime',
                label: translate('ui.run_settings'),
                children: (
                  <Suspense fallback={<Spin />}>
                    <SiteRuntimePanel
                      entryModule={entryModule}
                      id={id}
                      manageable={manageable}
                      pending={pending}
                      runtime={runtime}
                      runtimeCallable={runtimeCallable}
                      save={save}
                      site={loadedSite}
                    />
                  </Suspense>
                ),
              },
              {
                key: 'runtime-logs',
                label: translate('ui.runtime_logs'),
                children: (
                  <Suspense fallback={<Spin />}>
                    <SiteRuntimeLogsPanel projectLogs={projectLogs} tab={tab} />
                  </Suspense>
                ),
              },
            ]
          : [
              {
                key: 'proxy',
                label: translate('ui.reverse_proxy'),
                children: (
                  <Suspense fallback={<Spin />}>
                    <SiteProxyPanel
                      error={error}
                      manageable={manageable}
                      pending={pending}
                      save={save}
                      site={loadedSite}
                    />
                  </Suspense>
                ),
              },
            ]),
        ...(projectType === 'python'
          ? [
              {
                key: 'wsgi',
                label: '',
                children: (
                  <Suspense fallback={<Spin />}>
                    <SiteWsgiPanel site={loadedSite} tab={tab} />
                  </Suspense>
                ),
              },
            ]
          : []),
        ...(runtime === 'python' || runtime === 'nodejs'
          ? [
              {
                key: 'dependencies',
                label: translate('ui.environmental_management_2'),
                children: (
                  <ProjectDependencies
                    key={loadedSite.runtimeEnvironment}
                    site={loadedSite}
                  />
                ),
              },
            ]
          : []),
        ...(runtime
          ? [
              {
                key: 'runtime-load',
                label: translate('ui.load_status'),
                children:
                  tab === 'runtime-load' ? <ProjectLoad id={id} /> : null,
              },
              {
                key: 'runtime-service',
                label: translate('ui.service_status'),
                children:
                  tab === 'runtime-service' ? (
                    <ProjectService
                      site={loadedSite}
                      manageable={manageable}
                      onChanged={finish}
                    />
                  ) : null,
              },
            ]
          : []),
        {
          key: 'ssl',
          label: 'SSL',
          children: (
            <Suspense fallback={<Spin />}>
              <SiteSslPanel
                finish={finish}
                id={id}
                manageable={manageable}
                pending={pending}
                setError={setError}
                setPending={setPending}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        {
          key: 'rewrite',
          label: translate('ui.hypocrisy'),
          children: (
            <Suspense fallback={<Spin />}>
              <SiteRewritePanel
                key={id}
                apply={apply}
                canRewrite={canRewrite}
                id={id}
                manageable={manageable}
                pending={pending}
                rewrite={rewrite}
                runtime={runtime}
                setRewrite={setRewrite}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        {
          key: 'redirect',
          label: translate('ui.redirect'),
          children: (
            <Suspense fallback={<Spin />}>
              <SiteRedirectPanel
                apply={apply}
                id={id}
                manageable={manageable}
                pending={pending}
                site={loadedSite}
              />
            </Suspense>
          ),
        },
        {
          key: 'logs',
          label: translate('ui.logs'),
          children:
            tab === 'logs' ? (
              <SiteLogs id={id} directory={loadedSite?.logDirectory} />
            ) : null,
        },
        {
          key: 'config',
          label: translate('ui.website_openresty_configuration'),
          children: (
            <Suspense fallback={<Spin />}>
              <SiteConfigPanel
                key={id}
                config={config}
                id={id}
                manageable={manageable}
                pending={pending}
                setPending={setPending}
              />
            </Suspense>
          ),
        },
        {
          key: 'snapshots',
          label: translate('ui.configure_snapshot'),
          children:
            tab === 'snapshots' ? (
              <Suspense fallback={<Spin />}>
                <SiteSnapshotsPanel
                  id={id}
                  manageable={manageable}
                  onRestored={() => {
                    void finish();
                  }}
                />
              </Suspense>
            ) : null,
        },
        {
          key: 'extras',
          label: translate('ui.maintenance_performance'),
          children:
            tab === 'extras' ? (
              <Suspense fallback={<Spin />}>
                <SiteExtrasPanel
                  id={id}
                  manageable={manageable}
                  onSaved={() => {
                    void finish();
                  }}
                />
              </Suspense>
            ) : null,
        },
        {
          key: 'traffic-limit',
          label: translate('ui.traffic_limit'),
          children:
            tab === 'traffic-limit' ? (
              <Suspense fallback={<Spin />}>
                <SiteTrafficLimitPanel
                  id={id}
                  manageable={manageable}
                  onSaved={() => {
                    void finish();
                  }}
                />
              </Suspense>
            ) : null,
        },
        {
          key: 'hotlink',
          label: translate('ui.hotlink_protection'),
          children:
            tab === 'hotlink' ? (
              <Suspense fallback={<Spin />}>
                <SiteHotlinkPanel
                  id={id}
                  domains={loadedSite.domains}
                  manageable={manageable}
                  onSaved={() => {
                    void finish();
                  }}
                />
              </Suspense>
            ) : null,
        },
        {
          key: 'clone',
          label: translate('ui.cloning'),
          children:
            tab === 'clone' ? (
              <Suspense fallback={<Spin />}>
                <SiteClonePanel
                  manageable={manageable}
                  site={loadedSite}
                  onCloned={() => {
                    props.onChanged();
                  }}
                />
              </Suspense>
            ) : null,
        },
      ]
    : [];
  const tabs: NonNullable<TabsProps['items']> = sections.flatMap((section) => {
    const panel = panels.find(({ key }) => key === section.key);
    return panel ? [{ ...panel, ...section }] : [];
  });
  for (const action of pluginActions.data ?? []) {
    if (!action.embed) continue;
    const key = `plugin-${action.pluginId}`;
    tabs.push({
      key,
      label: action.title,
      children:
        key === tab ? (
          <Suspense fallback={<Spin />}>
            <PluginRuntime
              key={`${action.pluginId}:${action.version}:${id}`}
              id={action.pluginId}
              version={action.version}
              embeddedSiteId={id}
            />
          </Suspense>
        ) : null,
    });
  }

  return (
    <>
      {error && (
        <Alert
          type="error"
          showIcon
          message={translate('ui.save_failed')}
          description={
            <pre
              style={{
                whiteSpace: 'pre-wrap',
                fontFamily: MONO_FONT,
                maxHeight: LAYOUT.errorMaxHeight,
                overflow: 'auto',
              }}
            >
              {error}
            </pre>
          }
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {site.isError && site.data && (
        <Alert
          type="warning"
          message={translate(
            'ui.post_details_refreshed_failed_to_display_last_result',
          )}
          description={errorText(site.error)}
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {tab === 'config' && config.isError && config.data && (
        <Alert
          type="warning"
          message={translate(
            'ui.profile_refreshing_failed_showing_last_result',
          )}
          description={errorText(config.error)}
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {site.isPending ? (
        <Spin />
      ) : site.isError && !site.data ? (
        <Alert
          type="error"
          message={errorText(site.error)}
          action={
            <Button onClick={() => void site.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      ) : (
        site.data && (
          <>
            {!site.data.effectiveRunning && (
              <Alert
                type="warning"
                showIcon
                message={
                  site.data.enabled
                    ? runtime
                      ? translate(
                          'ui.the_project_or_openresty_is_not_running_so',
                        )
                      : translate(
                          'ui.site_enabled_openresty_service_is_currently_not_running',
                        )
                    : runtime
                      ? translate(
                          'ui.project_stopped_and_can_be_started_on_the',
                        )
                      : translate('ui.site_configuration_disabled')
                }
                style={{ marginBottom: SPACING.lg }}
              />
            )}
            {!!launchActions?.length && (
              <Space
                wrap
                size={SPACING.sm}
                style={{ marginBottom: SPACING.md }}
              >
                {launchActions.map((action) => (
                  <Button
                    key={action.pluginId}
                    onClick={() =>
                      void navigate(
                        `/p/${encodeURIComponent(action.pluginId)}?siteId=${encodeURIComponent(id)}`,
                      )
                    }
                  >
                    {action.title}
                  </Button>
                ))}
              </Space>
            )}
            <Tabs
              className="website-settings-tabs"
              style={{ flex: 1, minHeight: 0 }}
              tabPosition={screens.md ? 'left' : 'top'}
              activeKey={
                initialTab || tabs.some(({ key }) => key === tab)
                  ? tab
                  : tabs[0]?.key
              }
              onChange={(value) => {
                setTab(value);
                setError('');
              }}
              items={
                initialTab && !tabs.some(({ key }) => key === tab)
                  ? [
                      ...tabs,
                      {
                        key: tab,
                        label: translate('ui.page_does_not_exist'),
                        children: (
                          <Alert
                            showIcon
                            type="warning"
                            message={translate(
                              'ui.this_item_does_not_have_a_page_to',
                            )}
                          />
                        ),
                      },
                    ]
                  : tabs
              }
            />
          </>
        )
      )}
    </>
  );
}
