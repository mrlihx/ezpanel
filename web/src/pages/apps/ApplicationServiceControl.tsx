import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Button, Input, Modal, Popover, Space, theme } from 'antd';
import { Pause, Play } from 'lucide-react';
import {
  applicationService,
  uninstallApplication,
  type Application,
} from '../../api/software';
import { useMessageBox } from '../../stores/messageBox';
import ApplicationSettings from './ApplicationSettings';
export default function ApplicationServiceControl({
  app,
  onChanged,
  onAuthentication,
  disabled = false,
  onUninstall,
}: {
  app: Application;
  onChanged: () => void;
  onAuthentication?: () => void;
  disabled?: boolean;
  onUninstall?: () => void;
}) {
  const { message, modal } = App.useApp();
  const { token } = theme.useToken();
  const [open, setOpen] = useState(false);
  const [hover, setHover] = useState(false);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [confirmation, setConfirmation] = useState('');
  const control = async (action: 'start' | 'stop' | 'restart' | 'reload') => {
    setHover(false);
    setBusy(true);
    try {
      await applicationService(app.id, action);
      void message.success(translate('ui.service_operation_completed'));
      onChanged();
    } finally {
      setBusy(false);
    }
  };
  const serviceAction = (action: 'start' | 'stop' | 'restart' | 'reload') => {
    if (app.id === 'openresty' && (action === 'stop' || action === 'restart')) {
      setHover(false);
      modal.confirm({
        title: `${action === 'stop' ? translate('ui.stop') : translate('ui.restart')} OpenResty？`,
        content: translate(
          'ui.site_access_may_be_interrupted_during_operation',
        ),
        onOk: () => control(action),
      });
      return;
    }
    void control(action).catch(() => {});
  };
  return (
    <>
      <Popover
        open={hover}
        onOpenChange={setHover}
        content={
          <Space>
            {app.running !== null && (
              <Button
                type="link"
                disabled={busy || disabled || !app.manageable}
                onClick={() => serviceAction(app.running ? 'stop' : 'start')}
              >
                {app.running ? translate('ui.stop') : translate('ui.start')}
              </Button>
            )}
            <Button
              type="link"
              disabled={busy || disabled || !app.manageable}
              onClick={() => serviceAction('restart')}
            >
              {translate('ui.restart')}
            </Button>
            {app.id === 'openresty' && (
              <Button
                type="link"
                disabled={busy || disabled || !app.manageable || !app.running}
                onClick={() => serviceAction('reload')}
              >
                {translate('ui.reload_configuration')}
              </Button>
            )}
          </Space>
        }
      >
        <Button
          disabled={!app.installed || disabled}
          loading={busy}
          icon={
            app.running ? (
              <Play
                size={13}
                strokeWidth={2.2}
                fill="currentColor"
                style={{ color: token.colorSuccess }}
              />
            ) : (
              <Pause
                size={13}
                strokeWidth={2.2}
                style={{ color: token.colorError }}
              />
            )
          }
          iconPosition="end"
          onClick={() => {
            setHover(false);
            setOpen(true);
          }}
        >
          {app.name}
          {app.version ? ` ${app.version}` : ''}
        </Button>
      </Popover>
      {open && (
        <ApplicationSettings
          app={app}
          onAuthentication={onAuthentication}
          busy={busy}
          control={serviceAction}
          onClose={() => setOpen(false)}
          uninstall={
            onUninstall ??
            (() => {
              setConfirmation('');
              setRemoving(true);
            })
          }
        />
      )}
      <Modal
        open={removing}
        title={translate('ui.uninstall_3', app.name)}
        onCancel={() => setRemoving(false)}
        confirmLoading={busy}
        okButtonProps={{ danger: true, disabled: confirmation !== app.name }}
        onOk={async () => {
          if (confirmation !== app.name) return;
          setBusy(true);
          try {
            const result = await uninstallApplication(
              app.id,
              app.confirmationName ?? confirmation,
            );
            setRemoving(false);
            setOpen(false);
            useMessageBox.getState().show(result.taskId);
            onChanged();
          } finally {
            setBusy(false);
          }
        }}
      >
        <Input
          aria-label={translate('ui.confirm_software_name')}
          placeholder={translate('ui.input_confirm_uninstall', app.name)}
          value={confirmation}
          onChange={(e) => setConfirmation(e.target.value)}
        />
      </Modal>
    </>
  );
}
