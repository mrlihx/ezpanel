import { t as translate } from '../../i18n';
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
          { key: 'overview', label: translate('ui.security_overview') },
          { key: 'sites', label: translate('ui.website_protection') },
          { key: 'lists', label: translate('ui.black_white_list') },
          { key: 'events', label: translate('ui.waf_logs') },
          { key: 'rules', label: translate('ui.protection_rules_2') },
          { key: 'global', label: translate('ui.global_settings') },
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
