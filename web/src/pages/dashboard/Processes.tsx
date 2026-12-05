import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Descriptions,
  Drawer,
  Flex,
  Input,
  Segmented,
  Skeleton,
  Space,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  processDetail,
  processes,
  type MonitorProcessFilter,
  type Process,
} from '../../api/sysinfo';
import { useIsAdmin } from '../../stores/auth';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { bytes, number } from './format';
import useProcessTermination from './useProcessTermination';

export default function Processes({
  live,
  onFilter,
}: {
  live: boolean;
  onFilter: (filter: MonitorProcessFilter) => void;
}) {
  const isAdmin = useIsAdmin();
  const fixedActions: 'right' | undefined = Grid.useBreakpoint().lg
    ? 'right'
    : undefined;
  const [sort, setSort] = useState<'cpu' | 'mem'>('cpu');
  const [keyword, setKeyword] = useState('');
  const [selected, setSelected] = useState<Process | null>(null);
  useEffect(() => {
    onFilter({ sort, keyword });
  }, [sort, keyword, onFilter]);
  const list = useQuery({
    queryKey: ['processes', sort, keyword],
    queryFn: ({ signal }) => processes(sort, keyword, signal),
    enabled: !live,
  });
  const detail = useQuery({
    queryKey: ['process-detail', selected?.pid, selected?.started],
    queryFn: ({ signal }) =>
      processDetail(selected!.pid, selected!.started, signal),
    enabled: isAdmin && selected !== null,
  });
  const terminateButton = useProcessTermination(() => setSelected(null));
  const data = detail.data;
  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      <Flex justify="space-between" gap={SPACING.md} wrap>
        <Input.Search
          placeholder={translate('ui.search_for_pid_name_or_user')}
          aria-label={translate('ui.search_process')}
          allowClear
          maxLength={256}
          onChange={(event) => {
            if (!event.target.value) setKeyword('');
          }}
          onSearch={(value) => setKeyword(value.trim())}
          style={{
            width: LAYOUT.dashboardProcessSearchWidth,
            maxWidth: '100%',
          }}
        />
        <Space size={SPACING.sm} wrap>
          <Segmented
            options={[
              { label: translate('ui.cpu_sorting'), value: 'cpu' },
              { label: translate('ui.memory_sorting'), value: 'mem' },
            ]}
            value={sort}
            onChange={setSort}
          />
          <Button loading={list.isFetching} onClick={() => void list.refetch()}>
            {translate('ui.refresh_2')}
          </Button>
        </Space>
      </Flex>
      {list.isError && (
        <Alert
          type="error"
          message={translate('ui.process_list_update_failed')}
          description={list.error.message}
          action={
            <Button onClick={() => void list.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <ContentSizedTable<Process>
        fillColumn="name"
        size="small"
        rowKey={(process) => `${process.pid}:${process.started}`}
        loading={list.isPending}
        pagination={false}
        scroll={{ y: LAYOUT.taskLogHeight }}
        dataSource={list.data}
        columns={[
          { title: 'PID', dataIndex: 'pid', align: 'right' },
          {
            title: translate('ui.name'),
            dataIndex: 'name',
            ellipsis: true,
            render: (value: string) => value || '--',
          },
          {
            title: translate('ui.user'),
            dataIndex: 'user',
            render: (value: string) => value || '--',
          },
          {
            title: 'CPU',
            dataIndex: 'cpu',
            align: 'right',
            render: (value: number | null) => number(value, '%'),
          },
          {
            title: translate('ui.intention_of_memory'),
            dataIndex: 'memoryBytes',
            align: 'right',
            render: (value: number | null) => bytes(value),
          },
          {
            title: translate('ui.memory_ratio'),
            dataIndex: 'mem',
            align: 'right',
            render: (value: number | null) => number(value, '%'),
          },
          {
            title: translate('ui.status_3'),
            dataIndex: 'status',
            render: (value: string[] | null, process) => (
              <Space direction="vertical" size={0}>
                <Typography.Text>{value?.join(', ') || '--'}</Typography.Text>
                {process.protected && (
                  <Tooltip title={process.protectedReason}>
                    <Typography.Text type="secondary">
                      {translate('ui.protected')}
                    </Typography.Text>
                  </Tooltip>
                )}
              </Space>
            ),
          },
          ...(isAdmin
            ? [
                {
                  title: translate('ui.actions_2'),
                  fixed: fixedActions,
                  render: (_: unknown, process: Process) => (
                    <Space size={0}>
                      <Button
                        type="link"
                        size="small"
                        onClick={() => setSelected(process)}
                      >
                        {translate('ui.details_2')}
                      </Button>
                      {terminateButton(process)}
                    </Space>
                  ),
                },
              ]
            : []),
        ]}
      />
      <Typography.Text type="secondary">
        {translate('ui.the_list_shows_a_maximum_of_100_processes')}
      </Typography.Text>
      <Drawer
        title={
          selected
            ? translate('ui.details_of_the_process_pid', selected.pid)
            : translate('ui.process_details')
        }
        open={isAdmin && selected !== null}
        onClose={() => setSelected(null)}
        width={LAYOUT.drawerWidth}
        extra={data && terminateButton(data)}
      >
        {detail.isPending ? (
          <Skeleton active />
        ) : detail.isError ? (
          <Alert
            type="error"
            message={translate('ui.failed_to_load_process_details')}
            description={detail.error.message}
            action={
              <Button onClick={() => void detail.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
          />
        ) : data ? (
          <Descriptions
            column={1}
            size="small"
            styles={{
              content: { overflowWrap: 'anywhere', whiteSpace: 'pre-wrap' },
            }}
            items={[
              [t('ui.name'), data.name || '--'],
              [t('ui.pid_parent_pid'), `${data.pid} / ${data.ppid}`],
              [t('ui.user'), data.user || '--'],
              ['CPU', number(data.cpu, '%')],
              [
                t('ui.memory'),
                `${bytes(data.memoryBytes)} · ${number(data.mem, '%')}`,
              ],
              [t('ui.status_3'), data.status?.join(', ') || '--'],
              [
                t('ui.start_time'),
                data.startedAt
                  ? new Date(data.startedAt).toLocaleString()
                  : '--',
              ],
              [t('ui.threads'), data.threads ?? '--'],
              [t('ui.executable'), data.exe || '--'],
              [t('ui.start_command'), data.command || '--'],
              [t('ui.working_directory'), data.cwd || '--'],
              [
                t('ui.termination_protection'),
                data.protected
                  ? data.protectedReason ||
                    t('ui.critical_process_termination_is_disabled')
                  : data.started <= 0
                    ? t('ui.start_time_unavailable_termination_is_disabled')
                    : t('ui.sigterm_is_available'),
              ],
            ].map(([label, children]) => ({
              key: String(label),
              label,
              children,
            }))}
          />
        ) : null}
      </Drawer>
    </Space>
  );
}
