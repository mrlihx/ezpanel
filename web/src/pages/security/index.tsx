import { t as translate } from '../../i18n';
import SectionTabs from '../../components/SectionTabs';
import { useParams } from 'react-router-dom';
import { Skeleton } from 'antd';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import Firewall from './Firewall';
import SSH from './SSH';
import Hardening from './Hardening';
import './security.css';
export default function SecurityPage() {
  const { section: requested, view } = useParams();
  const tabs = [
    { key: 'firewall', label: translate('ui.system_firewall') },
    { key: 'ssh', label: translate('ui.ssh_management') },
    { key: 'hardening', label: translate('ui.system_hardening') },
  ];
  const {
    tab: section,
    loading,
    invalid,
    selectTab,
  } = useRoutedTab(
    'security',
    '/security',
    requested,
    tabs.map(({ key }) => key),
  );
  if (invalid || (view && requested !== 'ssh'))
    return <RouteNotFound back="/security" />;
  if (loading) return <Skeleton active />;
  return (
    <div className="security-page">
      <SectionTabs activeKey={section} onChange={selectTab} items={tabs} />
      {section === 'firewall' ? (
        <Firewall />
      ) : section === 'ssh' ? (
        <SSH />
      ) : (
        <Hardening />
      )}
    </div>
  );
}
