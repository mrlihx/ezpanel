import { t as translate } from '../../i18n';
import { App, Badge, Button, Flex, Popover, Space, Typography } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { applicationService, databaseInstanceAction } from '../../api/software';
import DatabaseInstanceControl from './DatabaseInstanceControl';

type Instance = {
  id: string;
  name: string;
  running?: boolean;
  instanceId?: string;
  native?: boolean;
  version?: string;
  onAuthentication?: () => void;
};

const actions = {
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
};

export default function DatabaseInstancesStatus({
  engine,
  instances,
  onChanged,
}: {
  engine: string;
  instances: Instance[];
  onChanged: () => void;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const control = useMutation({
    mutationFn: ({
      instance,
      action,
    }: {
      instance: Instance;
      action: keyof typeof actions;
    }) =>
      instance.instanceId
        ? databaseInstanceAction(engine, instance.instanceId, action)
        : applicationService(engine, action),
    onSuccess: (_, { instance, action }) => {
      if (instance.instanceId)
        void client.invalidateQueries({
          queryKey: ['database-instance', engine, instance.instanceId],
        });
      onChanged();
      void message.success(
        translate('ui.already', instance.name, actions[action]),
      );
    },
  });
  const running = instances.filter((instance) => instance.running).length;
  const perform = (instance: Instance, action: keyof typeof actions) => {
    if (action === 'start') control.mutate({ instance, action });
    else
      modal.confirm({
        title: translate(
          'ui.confirm_action_on_target',
          actions[action],
          instance.name,
        ),
        onOk: () => control.mutateAsync({ instance, action }),
      });
  };
  return (
    <Popover
      trigger={['hover', 'click']}
      title={translate('ui.instances_of_databases')}
      content={
        <Flex
          vertical
          gap={8}
          style={{
            maxHeight: 320,
            overflowY: 'auto',
            maxWidth: 'calc(100vw - 48px)',
          }}
        >
          {instances.map((instance) => (
            <Flex
              key={instance.id}
              justify="space-between"
              align="center"
              gap={16}
              wrap
            >
              <Space>
                <Typography.Text>{instance.name}</Typography.Text>
                <Badge
                  status={instance.running ? 'success' : 'default'}
                  text={
                    instance.running === undefined
                      ? translate('ui.remote_connection')
                      : instance.running
                        ? translate('ui.running_2')
                        : translate('ui.stopped')
                  }
                />
              </Space>
              {(instance.instanceId || instance.native) && (
                <Space size={8}>
                  <Button
                    size="small"
                    disabled={control.isPending}
                    onClick={() =>
                      perform(instance, instance.running ? 'stop' : 'start')
                    }
                  >
                    {instance.running
                      ? translate('ui.stop')
                      : translate('ui.start')}
                  </Button>
                  <Button
                    size="small"
                    disabled={!instance.running || control.isPending}
                    onClick={() => perform(instance, 'restart')}
                  >
                    {translate('ui.restart')}
                  </Button>
                  {instance.instanceId && (
                    <DatabaseInstanceControl
                      link
                      engine={engine}
                      instanceId={instance.instanceId}
                      serverId={
                        engine === 'postgresql'
                          ? `pg:${instance.id}`
                          : instance.id
                      }
                      name={instance.name}
                      version={instance.version}
                      running={!!instance.running}
                      onChanged={onChanged}
                      onAuthentication={instance.onAuthentication}
                    />
                  )}
                </Space>
              )}
            </Flex>
          ))}
        </Flex>
      }
    >
      <Button loading={control.isPending}>
        <Badge
          status={running ? 'success' : 'default'}
          text={translate('ui.an_instance_running', instances.length, running)}
        />
      </Button>
    </Popover>
  );
}
