import { t as translate } from '../../i18n';
import { Skeleton } from 'antd';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import SectionTabs from '../../components/SectionTabs';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import AlertChannels from './AlertChannels';
import AlertLogs from './AlertLogs';
import AlertRules from './AlertRules';
import AlertTemplates from './AlertTemplates';
import AlertUptime from './AlertUptime';

export default function AlertNotifications({ active }: { active: boolean }) {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const { alertTab } = useParams();
  const { tab, loading, invalid } = useRoutedTab(
    'alerts',
    '/settings/alerts',
    active ? alertTab : undefined,
    ['rules', 'uptime', 'channels', 'templates', 'logs'],
    { keys: ['alertTab'], tab: active ? params.get('alertTab') : null },
    !active,
  );
  const ruleId = params.get('ruleId') ?? undefined;
  function selectTab(next: string, recordId?: string) {
    const query = recordId
      ? `?${new URLSearchParams({ ruleId: recordId })}`
      : '';
    void navigate(`/settings/alerts/${next}${query}`);
  }
  if (invalid) return <RouteNotFound back="/settings/alerts" />;
  if (loading) return <Skeleton active />;
  return (
    <SectionTabs
      activeKey={tab}
      onChange={(key) => selectTab(key)}
      items={[
        {
          key: 'rules',
          label: translate('ui.the_list_of_alarms'),
          children: (
            <AlertRules
              active={active && tab === 'rules'}
              openLogs={(rule) => selectTab('logs', rule.id)}
              openChannels={() => selectTab('channels')}
            />
          ),
        },
        {
          key: 'uptime',
          label: translate('ui.availability_checks'),
          children: <AlertUptime active={active && tab === 'uptime'} />,
        },
        {
          key: 'channels',
          label: translate('ui.police_settings'),
          children: <AlertChannels />,
        },
        {
          key: 'templates',
          label: translate('ui.alert_templates_tab'),
          children: <AlertTemplates />,
        },
        {
          key: 'logs',
          label: translate('ui.the_alarm_log'),
          children: (
            <AlertLogs
              key={ruleId}
              ruleId={ruleId}
              clearRule={() => selectTab('logs')}
            />
          ),
        },
      ]}
    />
  );
}
