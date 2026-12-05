import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Modal,
  Space,
  Spin,
  Tag,
} from 'antd';
import {
  changeWebsiteService,
  projectService,
  type Website,
} from '../../api/website';
import CronForm from '../cron/CronForm';
import { LAYOUT } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

const actions = {
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
};

export default function ProjectService({
  site,
  manageable,
  onChanged,
}: {
  site: Website;
  manageable: boolean;
  onChanged: () => Promise<void>;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [scheduleOpen, setScheduleOpen] = useState(false);
  const query = useQuery({
    queryKey: ['project-service', site.id],
    queryFn: ({ signal }) => projectService(site.id, signal),
  });
  const action = useMutation({
    mutationFn: (action: keyof typeof actions) =>
      changeWebsiteService(site, action),
    onSuccess: (_, action) =>
      void message.success(translate('ui.project_already', actions[action])),
    onError: (error) => void message.error(error.message),
    onSettled: async () => {
      await Promise.all([query.refetch(), onChanged()]);
    },
  });
  const data = query.data;
  if (query.isPending) return <Spin />;
  if (query.isLoadingError)
    return (
      <Alert
        type="error"
        message={query.error.message}
        action={
          <Button onClick={() => void query.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  if (!data) return null;
  const { container } = data;
  const ports = Object.entries(container.ports ?? {})
    .map(([port, host]) => `${port} → ${host}`)
    .join('，');
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {data.pending && (
        <Alert
          type="info"
          showIcon
          message={translate(
            'ui.run_configuration_saved_effective_next_time_start_or',
          )}
        />
      )}
      <Descriptions
        column={{ xs: 1, md: 2 }}
        size="small"
        bordered
        items={[
          {
            key: 'state',
            label: translate('ui.service_status'),
            children: (
              <Tag color={container.running ? 'green' : 'default'}>
                {container.running
                  ? translate('ui.running_2')
                  : site.runtimeConfigured
                    ? translate('ui.stopped')
                    : translate('ui.to_be_configured')}
              </Tag>
            ),
          },
          {
            key: 'port',
            label: translate('ui.configure_port'),
            children:
              data.configuredPort || translate('ui.automatic_recognition'),
          },
          {
            key: 'target',
            label: translate('ui.chile'),
            children: data.target || '—',
          },
          {
            key: 'bindings',
            label: translate('ui.port_map'),
            children: ports || '—',
          },
          {
            key: 'container',
            label: translate('ui.name_of_container'),
            children: container.name || '—',
          },
          {
            key: 'id',
            label: translate('ui.container_id'),
            children: container.id.slice(0, 12) || '—',
          },
          {
            key: 'image',
            label: translate('ui.image_container'),
            children: container.image || '—',
          },
          { key: 'pid', label: 'PID', children: container.pid || '—' },
          {
            key: 'started',
            label: translate('ui.start_time'),
            children:
              container.id &&
              container.startedAt &&
              !container.startedAt.startsWith('0001-')
                ? formatTime(container.startedAt)
                : '—',
          },
        ]}
      />
      <Space wrap>
        {(container.running
          ? (['stop', 'restart'] as const)
          : (['start'] as const)
        ).map((name) => (
          <Button
            key={name}
            disabled={
              !manageable || !site.runtimeConfigured || action.isPending
            }
            loading={action.isPending && action.variables === name}
            onClick={() =>
              modal.confirm({
                title: translate(
                  'ui.confirm_action_on_target',
                  actions[name],
                  site.name,
                ),
                onOk: () => action.mutateAsync(name),
              })
            }
          >
            {actions[name]}
          </Button>
        ))}
        <Button
          disabled={!site.runtimeConfigured}
          onClick={() => setScheduleOpen(true)}
        >
          {translate('ui.set_time_start_up')}
        </Button>
        <Button loading={query.isFetching} onClick={() => void query.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
      </Space>
      <Modal
        title={translate('ui.set_time_start_up')}
        open={scheduleOpen}
        width={LAYOUT.logDrawerWidth}
        footer={null}
        destroyOnHidden
        onCancel={() => setScheduleOpen(false)}
      >
        <CronForm
          project={site}
          onCancel={() => setScheduleOpen(false)}
          onSaved={() => {
            setScheduleOpen(false);
            void client.invalidateQueries({ queryKey: ['crons'] });
            void message.success(translate('ui.project_restart_scheduled'));
          }}
        />
      </Modal>
    </Space>
  );
}
