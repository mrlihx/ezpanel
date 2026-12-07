import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { FolderOpen, Plus, RotateCw } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  supervisorAction,
  supervisorPrograms,
  type SupervisorProgram,
} from '../../api/supervisor';
import SupervisorProgramEditor from './SupervisorProgramEditor';
import SupervisorLogs from './SupervisorLogs';
import { withNodeRoute } from '../../utils/nodeUrl';
import './supervisor.css';

export default function SupervisorPrograms({
  busy,
  active,
}: {
  busy: boolean;
  active: boolean;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [editing, setEditing] = useState<{
    program?: SupervisorProgram;
    raw: boolean;
  }>();
  const [logging, setLogging] = useState<SupervisorProgram>();
  const query = useQuery({
    queryKey: ['supervisor-programs'],
    queryFn: ({ signal }) => supervisorPrograms(signal),
    enabled: active,
  });
  const action = useMutation({
    mutationFn: supervisorAction,
    onSuccess: async () => {
      void client.invalidateQueries({
        queryKey: ['application-log-sources', 'supervisor'],
      });
      message.success(translate('ui.process_operation_completed'));
    },
    onSettled: () => query.refetch(),
  });
  const disabled = busy || action.isPending || !!query.data?.warning;
  const remove = (program: SupervisorProgram) => {
    let removeLogs = false;
    modal.confirm({
      title: translate('ui.remove_process', program.name),
      content: (
        <Space direction="vertical">
          <Typography.Text>
            {translate('ui.this_process_group_will_be_stopped_and_the')}
          </Typography.Text>
          <Checkbox
            onChange={(event) => {
              removeLogs = event.target.checked;
            }}
          >
            {translate('ui.remove_the_process_log_managed_by_the_panel')}
          </Checkbox>
        </Space>
      ),
      okButtonProps: { danger: true },
      onOk: () =>
        action.mutateAsync({
          name: program.name,
          revision: program.revision,
          action: 'delete',
          removeLogs,
        }),
    });
  };
  return (
    <div className="app-settings-stack">
      <div className="app-settings-toolbar">
        <Button
          type="primary"
          icon={<Plus size={16} />}
          disabled={disabled}
          onClick={() => setEditing({ raw: false })}
        >
          {translate('ui.add_daemon')}
        </Button>
        <Button
          icon={<RotateCw size={15} />}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {translate('ui.refresh_2')}
        </Button>
      </div>
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.data?.warning && (
        <Alert type="warning" message={query.data.warning} />
      )}
      <ContentSizedTable<SupervisorProgram>
        rowKey="name"
        size="small"
        fillColumn="remark"
        loading={query.isPending}
        dataSource={query.data?.list}
        scroll={{ x: 1150 }}
        pagination={{ pageSize: 10, hideOnSinglePage: true }}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name', width: 120 },
          {
            title: translate('ui.start_command'),
            dataIndex: 'command',
            ellipsis: true,
            width: 150,
          },
          { title: translate('ui.start_user'), dataIndex: 'user', width: 100 },
          {
            title: 'PID',
            key: 'pid',
            width: 100,
            render: (_, row) => (
              <Tooltip
                title={row.processes
                  .map(
                    (process) =>
                      `${process.name} · ${process.pid || '-'} · ${process.state} ${process.description}`,
                  )
                  .join('\n')}
              >
                <span>
                  {row.processes
                    .map((process) => process.pid)
                    .filter(Boolean)
                    .join(', ') || '-'}
                </span>
              </Tooltip>
            ),
          },
          {
            title: translate('ui.number_of_processes'),
            dataIndex: 'numprocs',
            width: 90,
          },
          { title: translate('ui.priority'), dataIndex: 'priority', width: 80 },
          {
            title: translate('ui.status_3'),
            key: 'state',
            width: 120,
            render: (_, row) => {
              const running = row.processes.filter(
                (process) => process.state === 'RUNNING',
              ).length;
              const failed = row.processes.some((process) =>
                ['FATAL', 'BACKOFF', 'EXITED'].includes(process.state),
              );
              return (
                <Tag
                  color={
                    running === row.numprocs
                      ? 'success'
                      : failed
                        ? 'error'
                        : 'default'
                  }
                >
                  {running
                    ? translate('ui.running_2')
                    : (row.processes[0]?.state ?? 'UNKNOWN')}
                </Tag>
              );
            },
          },
          {
            title: translate('ui.notes'),
            dataIndex: 'remark',
            width: 140,
            ellipsis: true,
          },
          {
            title: translate('ui.location'),
            key: 'directory',
            width: 65,
            render: (_, row) =>
              row.directory && (
                <Tooltip title={row.directory}>
                  <Button
                    type="text"
                    aria-label={translate('ui.open_run_directory')}
                    icon={<FolderOpen size={16} />}
                    href={withNodeRoute(
                      `/files?path=${encodeURIComponent(row.directory)}`,
                    )}
                    target="_blank"
                  />
                </Tooltip>
              ),
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            fixed: 'right',
            width: 300,
            render: (_, row) => {
              const running = row.processes.some((process) =>
                ['RUNNING', 'STARTING', 'BACKOFF'].includes(process.state),
              );
              return (
                <Space size={8} className="supervisor-actions">
                  <Button type="link" onClick={() => setLogging(row)}>
                    {translate('ui.logs')}
                  </Button>
                  <Button
                    type="link"
                    disabled={disabled}
                    onClick={() =>
                      action.mutate({
                        name: row.name,
                        action: running ? 'stop' : 'start',
                      })
                    }
                  >
                    {running ? translate('ui.stop') : translate('ui.start')}
                  </Button>
                  {running && (
                    <Button
                      type="link"
                      disabled={disabled}
                      onClick={() =>
                        action.mutate({ name: row.name, action: 'restart' })
                      }
                    >
                      {translate('ui.restart')}
                    </Button>
                  )}
                  <Button
                    type="link"
                    disabled={disabled || !row.editable}
                    onClick={() => setEditing({ program: row, raw: false })}
                  >
                    {translate('ui.edit_2')}
                  </Button>
                  <Button
                    type="link"
                    disabled={disabled || !row.editable}
                    onClick={() => setEditing({ program: row, raw: true })}
                  >
                    {translate('ui.profile')}
                  </Button>
                  <Button
                    type="link"
                    danger
                    disabled={disabled || !row.editable}
                    onClick={() => remove(row)}
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />
      {query.data?.list.some((row) => !row.editable) && (
        <Typography.Text type="secondary">
          {translate('ui.the_configuration_of_the_custom_process_group_should')}
        </Typography.Text>
      )}
      {editing && (
        <SupervisorProgramEditor
          {...editing}
          users={query.data?.users ?? []}
          onClose={() => setEditing(undefined)}
        />
      )}
      {logging && (
        <SupervisorLogs
          program={logging}
          onClose={() => setLogging(undefined)}
        />
      )}
    </div>
  );
}
