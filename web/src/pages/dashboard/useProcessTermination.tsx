import { t as translate } from '../../i18n';
import { App, Button, Space, Tooltip, Typography } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { terminateProcess, type Process } from '../../api/sysinfo';
import { SPACING } from '../../styles/tokens';

export default function useProcessTermination(onTerminated?: () => void) {
  const { modal, message } = App.useApp();
  const queryClient = useQueryClient();
  const terminate = useMutation({
    mutationFn: (process: Process) =>
      terminateProcess(process.pid, process.started),
    onSuccess: () => {
      message.success(
        translate(
          'ui.sending_sigterm_to_abort_request_refreshing_process_list',
        ),
      );
      onTerminated?.();
      void queryClient.invalidateQueries({ queryKey: ['processes'] });
      void queryClient.invalidateQueries({ queryKey: ['process-detail'] });
    },
  });
  const confirmTerminate = (process: Process) => {
    modal.confirm({
      title: translate(
        'ui.termination_of_process',
        process.name || process.pid,
      ),
      content: (
        <Space direction="vertical" size={SPACING.sm}>
          <Typography.Text>
            PID {process.pid}
            {translate('ui.users')}
            {process.user || '--'}
          </Typography.Text>
          <Typography.Text>
            {translate('ui.sigterm_will_be_sent_to_confirm_that_the')}
          </Typography.Text>
        </Space>
      ),
      okText: translate('ui.send_termination_request'),
      okButtonProps: { danger: true },
      cancelText: translate('ui.cancel_2'),
      onOk: () => terminate.mutateAsync(process),
    });
  };
  const terminateButton = (process: Process) => {
    const reason = process.protected
      ? process.protectedReason ||
        translate('ui.system_or_panel_key_process_no_termination')
      : process.started <= 0
        ? translate('ui.unable_to_confirm_process_start_time_no_termination')
        : '';
    return (
      <Tooltip title={reason}>
        <span>
          <Button
            type="link"
            size="small"
            danger
            disabled={Boolean(reason) || terminate.isPending}
            onClick={() => confirmTerminate(process)}
          >
            {translate('ui.termination')}
          </Button>
        </span>
      </Tooltip>
    );
  };
  return terminateButton;
}
