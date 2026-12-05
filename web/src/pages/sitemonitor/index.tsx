import { t as translate } from '../../i18n';
import { Suspense, lazy } from 'react';
import { Skeleton } from 'antd';
import { useParams } from 'react-router-dom';
import SectionTabs from '../../components/SectionTabs';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';

const Overview = lazy(() => import('./Overview'));
const Sites = lazy(() => import('./Sites'));
const Region = lazy(() => import('./Region'));
const Visitors = lazy(() => import('./Visitors'));
const Spiders = lazy(() => import('./Spiders'));
const Clients = lazy(() => import('./Clients'));
const URISource = lazy(() => import('./URISource'));
const StatusCodes = lazy(() => import('./StatusCodes'));
const Logs = lazy(() => import('./Logs'));
const Settings = lazy(() => import('./Settings'));

const SECTIONS = [
  'overview',
  'sites',
  'region',
  'visitors',
  'spiders',
  'clients',
  'uri',
  'status',
  'logs',
  'settings',
] as const;

export default function SiteMonitorPage() {
  const { section: requested } = useParams();
  const {
    tab: section,
    loading,
    invalid,
    selectTab,
  } = useRoutedTab('site-monitor', '/site-monitor', requested, [...SECTIONS]);

  if (invalid) return <RouteNotFound back="/site-monitor" />;
  if (loading) return <Skeleton active />;

  return (
    <div
      style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}
    >
      <SectionTabs
        activeKey={section}
        onChange={selectTab}
        items={[
          { key: 'overview', label: translate('ui.overview_2') },
          { key: 'sites', label: translate('ui.website_list') },
          { key: 'region', label: translate('ui.ip_area') },
          { key: 'visitors', label: translate('ui.visitors_information') },
          { key: 'spiders', label: translate('ui.web_crawlers') },
          { key: 'clients', label: translate('ui.client_statistics') },
          { key: 'uri', label: translate('ui.uri_source') },
          { key: 'status', label: translate('ui.status_code_statistics') },
          { key: 'logs', label: translate('ui.logs') },
          { key: 'settings', label: translate('ui.global_settings') },
        ]}
      />
      <Suspense fallback={<Skeleton active paragraph={{ rows: 8 }} />}>
        {section === 'overview' ? (
          <Overview />
        ) : section === 'sites' ? (
          <Sites />
        ) : section === 'region' ? (
          <Region />
        ) : section === 'visitors' ? (
          <Visitors />
        ) : section === 'spiders' ? (
          <Spiders />
        ) : section === 'clients' ? (
          <Clients />
        ) : section === 'uri' ? (
          <URISource />
        ) : section === 'status' ? (
          <StatusCodes />
        ) : section === 'logs' ? (
          <Logs />
        ) : (
          <Settings />
        )}
      </Suspense>
    </div>
  );
}
