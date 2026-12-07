import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  App,
  Badge,
  Button,
  Card,
  Descriptions,
  Divider,
  Flex,
  Modal,
  Popover,
  Space,
  Typography,
} from 'antd';
import { Monitor } from 'lucide-react';
import { panelStatus, restartSystem, type Overview } from '../../api/sysinfo';
import PanelUpdateModal from '../../components/PanelUpdateModal';
import { useIsAdmin } from '../../stores/auth';
import { useNodeStore } from '../../stores/node';
import { SPACING } from '../../styles/tokens';

export default function SystemBar({
  data,
  release,
}: {
  data: Overview;
  release: string;
}) {
  const { message, modal } = App.useApp();
  const isAdmin = useIsAdmin();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [open, setOpen] = useState(false);
  const [updateOpen, setUpdateOpen] = useState(false);
  const statusQuery = useQuery({
    queryKey: ['panel-status', activeNodeId],
    queryFn: ({ signal }) => panelStatus(signal),
    enabled: isAdmin,
    staleTime: 5 * 60 * 1000,
  });
  const restart = useMutation({
    mutationFn: restartSystem,
    onSuccess: (_, target) => {
      setOpen(false);
      message.success(
        target === 'panel'
          ? translate('ui.submitted_panel_restart_request')
          : translate('ui.submitted_server_restart_request'),
      );
    },
  });
  const confirmRestart = (target: 'panel' | 'server') => {
    const title =
      target === 'server'
        ? translate('ui.restart_server')
        : translate('ui.restart_panel');
    modal.confirm({
      title: translate('ui.confirmed', title),
      content:
        target === 'server'
          ? translate(
              'ui.websites_databases_and_other_services_will_be_temporarily',
            )
          : translate(
              'ui.the_panel_connection_will_be_temporarily_interrupted_during',
            ),
      okText: title,
      cancelText: translate('ui.cancel_2'),
      okButtonProps: { danger: true },
      autoFocusButton: 'cancel',
      onOk: () => restart.mutateAsync(target),
    });
  };
  const system = [
    data.platformName || data.platform || data.os || translate('ui.system'),
    data.platformVersion?.split('.')[0],
  ]
    .filter(Boolean)
    .join(' ');
  const uptime =
    data.uptime == null
      ? '--'
      : data.uptime < 3600
        ? translate('ui.min_2', Math.floor(data.uptime / 60))
        : translate(
            'ui.d_h',
            Math.floor(data.uptime / 86400),
            Math.floor((data.uptime % 86400) / 3600),
          );

  return (
    <>
      <Card size="small" className="apple-system-bar">
        <Flex justify="space-between" align="center" gap={SPACING.md} wrap>
          <Popover
            placement="bottomLeft"
            trigger={['hover', 'click']}
            content={
              <Descriptions
                column={1}
                size="small"
                style={{ maxWidth: 'min(360px, 75vw)' }}
                styles={{ content: { overflowWrap: 'anywhere' } }}
                items={[
                  {
                    key: 'release',
                    label: translate('ui.system'),
                    children: release,
                  },
                  {
                    key: 'uptime',
                    label: translate('ui.run_on'),
                    children: uptime,
                  },
                ]}
              />
            }
          >
            <Button
              type="text"
              className="apple-system-tag"
              icon={<Monitor size={15} strokeWidth={1.9} />}
              aria-label={translate('ui.check_the_system_details', system)}
            >
              {system}
            </Button>
          </Popover>
          <Space wrap size={SPACING.sm}>
            <Typography.Text strong style={{ fontSize: 13.5 }}>
              ezpanel {data.panelVersion || '--'}
            </Typography.Text>
            {isAdmin && (
              <>
                <Divider type="vertical" style={{ marginInline: 2 }} />
                <Badge
                  dot={Boolean(statusQuery.data?.hasUpdate)}
                  offset={[-2, 2]}
                >
                  <Button size="small" onClick={() => setUpdateOpen(true)}>
                    {translate('ui.update')}
                  </Button>
                </Badge>
                <Button size="small" onClick={() => setOpen(true)}>
                  {translate('ui.restart')}
                </Button>
              </>
            )}
          </Space>
        </Flex>
      </Card>
      <Modal
        title={translate('ui.restart_server_or_panel')}
        width={420}
        open={isAdmin && open}
        onCancel={() => {
          if (!restart.isPending) setOpen(false);
        }}
        footer={null}
        maskClosable={false}
        destroyOnHidden
      >
        <Flex gap={SPACING.md} style={{ paddingBlock: SPACING.xl }}>
          <Button
            size="large"
            style={{ flex: 1 }}
            onClick={() => confirmRestart('server')}
          >
            {translate('ui.restart_server')}
          </Button>
          <Button
            size="large"
            style={{ flex: 1 }}
            onClick={() => confirmRestart('panel')}
          >
            {translate('ui.restart_panel')}
          </Button>
        </Flex>
      </Modal>
      {isAdmin && updateOpen && (
        <PanelUpdateModal
          open={updateOpen}
          onClose={() => setUpdateOpen(false)}
        />
      )}
    </>
  );
}
