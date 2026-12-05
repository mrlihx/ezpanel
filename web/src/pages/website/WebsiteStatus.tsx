import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Button, Divider, Popover, Space, Tag } from 'antd';
import { Pause, Play } from 'lucide-react';
import { changeWebsiteService, type Website } from '../../api/website';

const labels = {
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
};
type Action = keyof typeof labels;

export default function WebsiteStatus({
  site,
  manageable,
  onSettings,
  onChanged,
}: {
  site: Website;
  manageable: boolean;
  onSettings: () => void;
  onChanged: () => void;
}) {
  const { message, modal } = App.useApp();
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  const managed = Boolean(site.runtimeVersion);
  const running = managed
    ? (site.runtimeRunning ?? site.effectiveRunning)
    : site.effectiveRunning;
  const needsSetup = managed && !site.runtimeConfigured;
  const disabled = busy || !manageable;
  const status = needsSetup
    ? translate('ui.to_be_configured')
    : running
      ? translate('ui.running_2')
      : site.enabled
        ? translate('ui.not_run')
        : translate('ui.stopped');

  async function execute(action: Action) {
    setOpen(false);
    setBusy(true);
    try {
      await changeWebsiteService(site, action);
      void message.success(
        translate('ui.already_2', labels[action], site.name),
      );
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.operation_failed'),
      );
    } finally {
      setBusy(false);
      onChanged();
    }
  }

  const button = (
    <Button
      type="text"
      size="small"
      className="website-status-button"
      disabled={disabled}
      loading={busy}
      aria-expanded={managed && !needsSetup ? open : undefined}
      onClick={
        needsSetup
          ? onSettings
          : !managed
            ? () => {
                const action = site.enabled ? 'stop' : 'start';
                modal.confirm({
                  title: translate(
                    'ui.confirm_action_on_target',
                    labels[action],
                    site.name,
                  ),
                  okText: labels[action],
                  okButtonProps: { danger: action === 'stop' },
                  onOk: () => execute(action),
                });
              }
            : undefined
      }
    >
      <Tag color={running ? 'success' : needsSetup ? 'warning' : 'default'}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
          {status}
          {running ? (
            <Play size={11} strokeWidth={2.2} fill="currentColor" />
          ) : (
            <Pause size={11} strokeWidth={2.2} />
          )}
        </span>
      </Tag>
    </Button>
  );
  if (!managed || needsSetup || disabled) return button;

  const actions: Action[] = running ? ['stop', 'restart'] : ['start'];
  return (
    <Popover
      placement="right"
      trigger={['hover', 'click']}
      open={open}
      onOpenChange={setOpen}
      content={
        <Space size={0} split={<Divider type="vertical" />}>
          {actions.map((action) => (
            <Button
              key={action}
              type="link"
              size="small"
              onClick={() => void execute(action).catch(() => {})}
            >
              {labels[action]}
            </Button>
          ))}
        </Space>
      }
    >
      {button}
    </Popover>
  );
}
