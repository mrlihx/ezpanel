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
          { key: 'overview', label: '概览' },
          { key: 'sites', label: '网站列表' },
          { key: 'region', label: 'IP地区' },
          { key: 'visitors', label: '访客信息' },
          { key: 'spiders', label: '蜘蛛管理' },
          { key: 'clients', label: '客户端统计' },
          { key: 'uri', label: 'URI/来源' },
          { key: 'status', label: '状态码统计' },
          { key: 'logs', label: '日志' },
          { key: 'settings', label: '全局设置' },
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
