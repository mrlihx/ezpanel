import { t as translate } from '../../../i18n';
import { useState } from 'react';
import {
  Button,
  Dropdown,
  Flex,
  Popover,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { useMutation, useQueries } from '@tanstack/react-query';
import { Ellipsis } from 'lucide-react';
import { request } from '../../../api/client';
import type { ComposeContainer } from '../../../api/composeProjects';
import type { DockerStats } from '../../../api/docker';
import ContentSizedTable from '../../../components/ContentSizedTable';
import { formatSize } from '../../../utils/format';

const states: Record<string, string> = {
  running: translate('ui.running_2'),
  exited: translate('ui.stopped'),
  paused: translate('ui.paused'),
  created: translate('ui.created_2'),
  restarting: translate('ui.restarting'),
  dead: translate('ui.abnormal_exit'),
  removing: translate('ui.removing'),
};

export function composeServiceName(row: ComposeContainer) {
  return row.Labels?.['com.docker.compose.service'] || '';
}

export function containerName(row: Pick<ComposeContainer, 'Id' | 'Names'>) {
  return row.Names?.[0]?.replace(/^\//, '') || row.Id.slice(0, 12);
}

function resourceUsage(stats?: DockerStats) {
  const cpu = stats?.cpu_stats;
  const previous = stats?.precpu_stats;
  const memory = stats?.memory_stats;
  const cores = cpu?.online_cpus || cpu?.cpu_usage?.percpu_usage?.length;
  const total = cpu?.cpu_usage?.total_usage;
  const previousTotal = previous?.cpu_usage?.total_usage;
  const cpuDelta = (total ?? 0) - (previousTotal ?? 0);
  const systemDelta =
    (cpu?.system_cpu_usage ?? 0) - (previous?.system_cpu_usage ?? 0);
  const cache =
    memory?.stats?.total_inactive_file ??
    memory?.stats?.inactive_file ??
    memory?.stats?.cache ??
    memory?.stats?.file ??
    0;
  const bytes = (size?: number) =>
    size !== undefined && size >= 0 ? formatSize(size) : '—';
  const used =
    memory?.usage === undefined ? undefined : Math.max(0, memory.usage - cache);
  return {
    cpu:
      previousTotal !== undefined && cpuDelta >= 0 && systemDelta > 0
        ? `${((cpuDelta / systemDelta) * (cores ?? 1) * 100).toFixed(1)}%`
        : '—',
    total:
      total === undefined
        ? '—'
        : translate('ui.sec_2', (total / 1e9).toFixed(1)),
    cpuTime:
      previousTotal === undefined || total === undefined || cpuDelta < 0
        ? '—'
        : cpuDelta < 1e6
          ? `${(cpuDelta / 1e3).toFixed(1)} µs`
          : `${(cpuDelta / 1e6).toFixed(1)} ms`,
    cores: cores ?? '—',
    memory: bytes(used),
    memoryPercent:
      used === undefined || !memory?.limit || memory.limit < 0
        ? '—'
        : `${((used / memory.limit) * 100).toFixed(2)}%`,
    cache: bytes(memory?.usage === undefined ? undefined : cache),
    limit: bytes(memory?.limit),
  };
}

function ContainerUsage({
  id,
  name,
  stats,
}: {
  id: string;
  name: string;
  stats?: DockerStats;
}) {
  const usage = resourceUsage(stats);
  const size = useMutation({
    mutationFn: () =>
      request<{ SizeRw?: number; SizeRootFs?: number }>(
        `/api/docker/containers/${encodeURIComponent(id)}`,
        { params: { size: true } },
      ),
  });
  const info = [
    [translate('ui.cpu_use'), usage.cpuTime],
    [translate('ui.total_cpu'), usage.total],
    [translate('ui.cpu_cores'), usage.cores],
    [translate('ui.memory_usage'), usage.memory],
    [translate('ui.cache_usage'), usage.cache],
    [translate('ui.memory_limit'), usage.limit],
  ];
  const sizeInfo = size.data
    ? [
        [translate('ui.writing_layers'), size.data.SizeRw],
        [translate('ui.root_file_system'), size.data.SizeRootFs],
      ].map(([label, bytes]) => [
        label,
        typeof bytes === 'number' && bytes >= 0 ? formatSize(bytes) : '—',
      ])
    : [];
  return (
    <Flex gap={6} align="center">
      <div className="compose-container-usage">
        <span>
          CPU <strong>{usage.cpu}</strong>
        </span>
        <span>
          {translate('ui.memory_2')}
          <strong>{usage.memoryPercent}</strong>
        </span>
      </div>
      <Popover
        title={translate('ui.resource_use_2', name)}
        trigger="click"
        placement="bottomRight"
        content={
          <Flex vertical gap={12} className="compose-resource-popover">
            <dl className="compose-resource-metrics">
              {[...info, ...sizeInfo].map(([label, value]) => (
                <div key={label}>
                  <dt>{label}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
            <Button
              size="small"
              loading={size.isPending}
              onClick={() => size.mutate()}
            >
              {translate('ui.retrieving_container_size')}
            </Button>
          </Flex>
        }
      >
        <Button
          type="text"
          size="small"
          icon={<Ellipsis size={16} />}
          aria-label={translate('ui.view_cpu_memory_and_container_size', name)}
        />
      </Popover>
    </Flex>
  );
}

export default function ComposeServicesTab({
  containers,
  active,
  onChanged,
  onContainer,
  onTerminal,
}: {
  containers: ComposeContainer[];
  active: boolean;
  onChanged: () => void;
  onContainer: (id: string, name: string, tab: string) => void;
  onTerminal: (id: string) => void;
}) {
  const [busy, setBusy] = useState<string>();
  const running = containers.filter((row) => row.State === 'running');
  const stats = useQueries({
    queries: running.map((row) => ({
      queryKey: ['compose-container-usage', row.Id],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        request<DockerStats>(
          `/api/docker/containers/${encodeURIComponent(row.Id)}/stats`,
          {
            signal,
            silentError: true,
          },
        ),
      enabled: active,
      refetchInterval: active ? 5000 : (false as const),
      retry: false,
    })),
  });
  const usage = new Map(running.map((row, i) => [row.Id, stats[i].data]));

  async function run(id: string, action: string) {
    setBusy(id);
    try {
      await request(`/api/docker/containers/${encodeURIComponent(id)}/action`, {
        method: 'POST',
        data: { action },
      });
      onChanged();
    } catch {
      // 请求错误由统一 API 提示展示。
    } finally {
      setBusy(undefined);
    }
  }

  return (
    <ContentSizedTable
      fillColumn="name"
      rowKey="Id"
      dataSource={containers}
      pagination={false}
      scroll={{ y: 236 }}
      size="small"
      locale={{
        emptyText: translate('ui.no_containers_available_for_the_project'),
      }}
      columns={[
        {
          key: 'name',
          title: translate('ui.name_of_container'),
          render: (_, row) => {
            const name = containerName(row);
            const service = composeServiceName(row);
            const details = [service, row.Image].filter(Boolean).join(' · ');
            const ports = row.Ports?.map(
              ({ PublicPort, PrivatePort, Type }) =>
                `${PublicPort ? `${PublicPort} → ` : ''}${PrivatePort}/${Type}`,
            ).join('、');
            return (
              <div className="compose-service-name">
                <Button
                  type="link"
                  size="small"
                  onClick={() => onContainer(row.Id, name, 'status')}
                >
                  {name}
                </Button>
                {details && (
                  <Tooltip title={[details, ports].filter(Boolean).join(' · ')}>
                    <Typography.Text type="secondary" ellipsis>
                      {details}
                    </Typography.Text>
                  </Tooltip>
                )}
              </div>
            );
          },
        },
        {
          key: 'state',
          title: translate('ui.status_3'),
          render: (_, row) => (
            <Tag
              color={
                row.State === 'running'
                  ? 'success'
                  : row.State === 'dead'
                    ? 'error'
                    : undefined
              }
              title={row.Status}
            >
              {states[row.State] || row.Status}
            </Tag>
          ),
        },
        {
          key: 'usage',
          title: translate('ui.resource_use'),
          render: (_, row) => (
            <ContainerUsage
              id={row.Id}
              name={containerName(row)}
              stats={usage.get(row.Id)}
            />
          ),
        },
        {
          key: 'actions',
          title: translate('ui.actions_2'),
          render: (_, row) => {
            const name = containerName(row);
            const started = ['running', 'paused', 'restarting'].includes(
              row.State,
            );
            const action = started ? 'stop' : 'start';
            return (
              <Space size={4}>
                <Button
                  type="link"
                  size="small"
                  disabled={!active || row.State !== 'running'}
                  onClick={() => onTerminal(row.Id)}
                >
                  {translate('ui.terminal')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => onContainer(row.Id, name, 'logs')}
                >
                  {translate('ui.logs')}
                </Button>
                <Dropdown
                  trigger={['click']}
                  menu={{
                    items: [
                      {
                        key: action,
                        label: started
                          ? translate('ui.stop')
                          : translate('ui.start'),
                        disabled: !active || !!busy,
                      },
                      {
                        key: 'restart',
                        label: translate('ui.restart'),
                        disabled: !active || !!busy,
                      },
                      {
                        key: 'stats',
                        label: translate('ui.real_time_monitoring'),
                      },
                    ],
                    onClick: ({ key }) => {
                      if (key === 'stats') onContainer(row.Id, name, key);
                      else void run(row.Id, key);
                    },
                  }}
                >
                  <Button
                    type="text"
                    size="small"
                    loading={busy === row.Id}
                    icon={<Ellipsis size={16} />}
                    aria-label={translate('ui.more_container_operations', name)}
                  />
                </Dropdown>
              </Space>
            );
          },
        },
      ]}
    />
  );
}
