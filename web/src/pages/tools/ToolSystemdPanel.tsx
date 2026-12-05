import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import {
  Alert,
  App,
  Button,
  Drawer,
  Input,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  getSystemdLogs,
  listSystemdServices,
  runSystemdAction,
  type SystemdAction,
  type SystemdService,
} from '../../api/toolbox';

const stateOptions = [
  { value: 'all', label: translate('ui.all_status') },
  { value: 'active', label: translate('ui.running_2') },
  { value: 'inactive', label: translate('ui.stopped') },
  { value: 'failed', label: translate('ui.failed') },
];

const enabledOptions = [
  { value: 'all', label: translate('ui.all_startup_status') },
  { value: 'enabled', label: translate('ui.enabled_2') },
  { value: 'disabled', label: translate('ui.not_enabled') },
];

const lineCountOptions = [
  { value: 100, label: translate('ui.recent_100_lines') },
  { value: 200, label: translate('ui.most_recently_200_rows') },
  { value: 500, label: translate('ui.most_recent_500_rows') },
  { value: 1000, label: translate('ui.recent_1000_lines') },
];

const actionLabels: Record<SystemdAction, string> = {
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
  reload: translate('ui.reload_2'),
  enable: translate('ui.activate_startup'),
  disable: translate('ui.disable_starter'),
};

function renderStateTag(row: SystemdService) {
  const active = row.activeState;
  const sub = row.subState ? ` (${row.subState})` : '';
  if (active === 'active') {
    return (
      <Tag color="success">
        {translate('ui.running_2')}
        {sub}
      </Tag>
    );
  }
  if (active === 'failed') {
    return (
      <Tag color="error">
        {translate('ui.failed')}
        {sub}
      </Tag>
    );
  }
  if (active === 'activating' || active === 'reloading') {
    return (
      <Tag color="processing">
        {translate('ui.starting')}
        {sub}
      </Tag>
    );
  }
  return (
    <Tag color="default">
      {translate('ui.stopped')}
      {sub}
    </Tag>
  );
}

export default function ToolSystemdPanel({ active }: { active: boolean }) {
  const { message, modal } = App.useApp();
  const [search, setSearch] = useState('');
  const q = useDebouncedValue(search.trim());
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(15);
  const [stateFilter, setStateFilter] = useState('all');
  const [enabledFilter, setEnabledFilter] = useState('all');
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logLines, setLogLines] = useState(200);

  const params = {
    q,
    page,
    page_size: size,
    state: stateFilter,
    enabled: enabledFilter,
  };
  const systemd = useQuery({
    queryKey: ['toolbox', 'systemd', 'services', params],
    queryFn: ({ signal }) => listSystemdServices(params, signal),
    enabled: active,
  });

  const actionMutation = useMutation({
    mutationFn: ({ name, action }: { name: string; action: SystemdAction }) =>
      runSystemdAction(name, action),
    onSuccess: async (_, { name, action }) => {
      void message.success(
        translate('ui.implemented', actionLabels[action], name),
      );
      await systemd.refetch();
    },
  });

  const logsQuery = useQuery({
    queryKey: ['toolbox', 'systemd', 'logs', logTarget, logLines],
    queryFn: () => getSystemdLogs(logTarget!, logLines),
    enabled: !!logTarget,
  });

  if (systemd.data && !systemd.data.supported) {
    return (
      <Alert
        type="info"
        showIcon
        message={translate(
          'ui.systemd_service_management_is_not_supported_in_the',
        )}
        description={translate(
          'ui.systemctl_is_unavailable_in_this_environment_it_requires',
        )}
      />
    );
  }

  function triggerAction(
    row: SystemdService,
    action: SystemdAction,
    needConfirm = false,
  ) {
    const run = () => actionMutation.mutateAsync({ name: row.name, action });
    if (!needConfirm) {
      void run();
      return;
    }
    modal.confirm({
      title: translate('ui.confirmed_service', actionLabels[action], row.name),
      okText: actionLabels[action],
      okButtonProps: action === 'stop' ? { danger: true } : undefined,
      onOk: run,
    });
  }

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap style={{ width: '100%', justifyContent: 'space-between' }}>
        <Space wrap>
          <Input
            allowClear
            placeholder={translate('ui.search_service_name_or_description')}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
            style={{ width: 260 }}
          />
          <Select
            aria-label={translate('ui.run_status_filter')}
            value={stateFilter}
            onChange={(value) => {
              setStateFilter(value);
              setPage(1);
            }}
            options={stateOptions}
            style={{ width: 140 }}
          />
          <Select
            aria-label={translate('ui.open_self_screening')}
            value={enabledFilter}
            onChange={(value) => {
              setEnabledFilter(value);
              setPage(1);
            }}
            options={enabledOptions}
            style={{ width: 150 }}
          />
        </Space>
        <Button
          loading={systemd.isFetching}
          onClick={() => void systemd.refetch()}
        >
          {translate('ui.refresh_2')}
        </Button>
      </Space>

      {systemd.error && <Alert type="error" message={systemd.error.message} />}
      <Table<SystemdService>
        rowKey="name"
        size="middle"
        loading={systemd.isLoading}
        dataSource={systemd.data?.list}
        locale={{
          emptyText: translate('ui.no_matching_systemd_service_for_now'),
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: systemd.data?.total,
          onChange(next, nextSize) {
            setPage(nextSize === size ? next : 1);
            setSize(nextSize);
          },
          showSizeChanger: true,
          showTotal: (total) => translate('ui.services', total),
        }}
        columns={[
          {
            title: translate('ui.service_name'),
            dataIndex: 'name',
            width: 260,
            render: (name: string, row) => (
              <Space size={6}>
                <Typography.Text code>{name}</Typography.Text>
                {row.protected && (
                  <Tag color="gold">{translate('ui.cores_2')}</Tag>
                )}
              </Space>
            ),
          },
          {
            title: translate('ui.description'),
            dataIndex: 'description',
            ellipsis: true,
            render: (value: string) => value || '—',
          },
          {
            title: translate('ui.status_4'),
            dataIndex: 'activeState',
            width: 170,
            render: (_, row) => renderStateTag(row),
          },
          {
            title: translate('ui.turn_yourself_on_2'),
            dataIndex: 'enabled',
            width: 110,
            render: (enabled: boolean, row) => {
              const immutable =
                row.unitFileState === 'static' ||
                row.unitFileState === 'masked' ||
                row.unitFileState === 'indirect';
              const blocked = !!row.protected && enabled;
              const disabled = immutable || blocked;
              const tip = blocked
                ? translate(
                    'ui.protected_system_services_must_remain_enabled_at_boot',
                  )
                : immutable
                  ? translate(
                      'ui.boot_settings_cannot_be_changed_while_the_service',
                      row.unitFileState,
                    )
                  : undefined;
              const pending =
                actionMutation.isPending &&
                actionMutation.variables?.name === row.name &&
                (actionMutation.variables.action === 'enable' ||
                  actionMutation.variables.action === 'disable');
              const sw = (
                <Switch
                  aria-label={translate('ui.turn_yourself_on', row.name)}
                  checked={enabled}
                  disabled={disabled}
                  loading={pending}
                  checkedChildren={translate('ui.on')}
                  unCheckedChildren={translate('ui.off')}
                  onChange={(checked) =>
                    triggerAction(row, checked ? 'enable' : 'disable')
                  }
                />
              );
              return tip ? <Tooltip title={tip}>{sw}</Tooltip> : sw;
            },
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            width: 220,
            render: (_, row) => {
              const rowBusy =
                actionMutation.isPending &&
                actionMutation.variables?.name === row.name;
              const isActive = row.activeState === 'active';
              return (
                <Space size={4}>
                  <Button
                    type="link"
                    size="small"
                    disabled={isActive || rowBusy}
                    onClick={() => triggerAction(row, 'start')}
                  >
                    {translate('ui.start')}
                  </Button>
                  <Tooltip
                    title={
                      row.protected
                        ? translate(
                            'ui.the_protected_core_services_are_prohibited_from_stopping',
                          )
                        : undefined
                    }
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      disabled={!isActive || !!row.protected || rowBusy}
                      onClick={() => triggerAction(row, 'stop', true)}
                    >
                      {translate('ui.stop')}
                    </Button>
                  </Tooltip>
                  <Button
                    type="link"
                    size="small"
                    disabled={rowBusy}
                    onClick={() => triggerAction(row, 'restart', true)}
                  >
                    {translate('ui.restart')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => setLogTarget(row.name)}
                  >
                    {translate('ui.logs')}
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />

      <Drawer
        title={
          logTarget
            ? translate('ui.service_log_2', logTarget)
            : translate('ui.service_log')
        }
        open={!!logTarget}
        onClose={() => setLogTarget(null)}
        width={780}
        extra={
          <Space>
            <Select
              size="small"
              value={logLines}
              onChange={setLogLines}
              options={lineCountOptions}
              style={{ width: 130 }}
            />
            <Button
              size="small"
              loading={logsQuery.isFetching}
              onClick={() => void logsQuery.refetch()}
            >
              {translate('ui.refresh_2')}
            </Button>
          </Space>
        }
      >
        {logsQuery.error && (
          <Alert
            type="error"
            message={logsQuery.error.message}
            style={{ marginBottom: 12 }}
          />
        )}
        {logsQuery.data && !logsQuery.data.supported ? (
          <Alert
            type="info"
            showIcon
            message={translate(
              'ui.service_logs_are_unavailable_because_journalctl_is_missing',
            )}
          />
        ) : (
          <pre
            style={{
              margin: 0,
              padding: 12,
              background: '#111827',
              color: '#e5e7eb',
              borderRadius: 6,
              fontSize: 12,
              lineHeight: 1.5,
              maxHeight: 'calc(100vh - 140px)',
              overflow: 'auto',
              whiteSpace: 'pre-wrap',
              wordBreak: 'break-all',
            }}
          >
            {logsQuery.isPending
              ? translate('ui.loading_log')
              : logsQuery.data?.content?.trim() ||
                translate('ui.no_log_output_for_now')}
          </pre>
        )}
      </Drawer>
    </Space>
  );
}
