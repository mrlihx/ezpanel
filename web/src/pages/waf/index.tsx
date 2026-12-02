import { Skeleton } from 'antd';
import { useParams } from 'react-router-dom';
import SectionTabs from '../../components/SectionTabs';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import Overview from './Overview';
import GlobalSettings from './GlobalSettings';
import BlackWhiteLists from './BlackWhiteLists';
import Events from './Events';
import Rules from './Rules';
import Sites from './Sites';
import './waf.css';

const SECTIONS = [
  'overview',
  'sites',
  'lists',
  'events',
  'rules',
  'global',
] as const;

export default function WAFPage() {
  const { section: requested } = useParams();
  const {
    tab: section,
    loading,
    invalid,
    selectTab,
  } = useRoutedTab('waf', '/waf', requested, [...SECTIONS]);
  if (invalid) return <RouteNotFound back="/waf" />;
  if (loading) return <Skeleton active />;
  return (
    <div className="waf-page">
      <SectionTabs
        activeKey={section}
        onChange={selectTab}
        items={[
          { key: 'overview', label: '安全概览' },
          { key: 'sites', label: '网站防护' },
          { key: 'lists', label: '黑白名单' },
          { key: 'events', label: '防护日志' },
          { key: 'rules', label: '防护规则' },
          { key: 'global', label: '全局设置' },
        ]}
      />
      {section === 'overview' ? (
        <Overview />
      ) : section === 'sites' ? (
        <Sites />
      ) : section === 'lists' ? (
        <BlackWhiteLists />
      ) : section === 'events' ? (
        <Events />
      ) : section === 'rules' ? (
        <Rules />
      ) : (
        <GlobalSettings />
      )}
    </div>
  );
}
