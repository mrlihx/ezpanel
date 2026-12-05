import { t as translate } from '../../i18n';
import { Button, Space, Switch, Typography } from 'antd';
import { applicationService, saveApplicationGuard } from '../../api/software';
import DockerSettings from './DockerSettings';

import type { DockerPageState } from './useDockerPage';

export default function DockerSettingsPanel({
  busy,
  guard,
  message,
  modal,
  online,
  overview,
  run,
  settingsRoute,
}: Pick<
  DockerPageState,
  | 'busy'
  | 'guard'
  | 'message'
  | 'modal'
  | 'online'
  | 'overview'
  | 'run'
  | 'settingsRoute'
>) {
  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Space wrap>
        <Button
          disabled={!overview.data?.installed || online || busy}
          onClick={() => run(() => applicationService('docker', 'start'))}
        >
          {translate('ui.start')}
        </Button>
        <Button
          disabled={!online || busy}
          onClick={() =>
            modal.confirm({
              title: translate('ui.stop_docker_services'),
              content: translate(
                'ui.services_relying_on_docker_may_be_disrupted',
              ),
              onOk: () => run(() => applicationService('docker', 'stop')),
            })
          }
        >
          {translate('ui.stop')}
        </Button>
        <Button
          disabled={!overview.data?.installed || busy}
          onClick={() =>
            modal.confirm({
              title: translate('ui.restart_docker_service'),
              content: translate(
                'ui.packagings_that_are_not_configured_live_restore_may',
              ),
              onOk: () => run(() => applicationService('docker', 'restart')),
            })
          }
        >
          {translate('ui.restart')}
        </Button>
        <Button
          disabled={!online || busy}
          onClick={() =>
            run(async () => {
              await applicationService('docker', 'reload');
              message.success(
                translate('ui.docker_configuration_reload_started'),
              );
            })
          }
        >
          {translate('ui.reload_configuration')}
        </Button>
        <Typography.Text>{translate('ui.process_guardian')}</Typography.Text>
        <Switch
          disabled={!guard.data || busy}
          checked={guard.data?.enabled}
          onChange={(enabled) =>
            run(() =>
              saveApplicationGuard(
                'docker',
                enabled,
                guard.data!.restartSeconds,
              ),
            )
          }
        />
      </Space>
      <DockerSettings
        tab={settingsRoute.tab}
        setTab={settingsRoute.selectTab}
        installed={!!overview.data?.installed}
        busy={busy}
        run={run}
      />
    </Space>
  );
}
