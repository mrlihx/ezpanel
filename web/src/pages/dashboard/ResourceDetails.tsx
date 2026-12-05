import { t as translate } from '../../i18n';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  ConfigProvider,
  Descriptions,
  Popover,
  Space,
  Typography,
  type ThemeConfig,
} from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  processes,
  type Disk,
  type Overview,
  type Process,
} from '../../api/sysinfo';
import { SPACING } from '../../styles/tokens';
import { bytes, number } from './format';
import { useIsAdmin } from '../../stores/auth';
import useProcessTermination from './useProcessTermination';

export type ResourceKind = 'load' | 'cpu' | 'memory' | 'disk';
type Field = [string, ReactNode];

const detailsTheme: ThemeConfig = {
  components: {
    Descriptions: {
      titleMarginBottom: SPACING.xs,
      paddingXS: SPACING.xs,
      fontSizeLG: 14,
    },
    Table: {
      cellPaddingBlockSM: SPACING.xs,
      cellPaddingInlineSM: 6,
      cellFontSizeSM: 13,
    },
  },
};

function fields(title: string, items: Field[]) {
  return (
    <Descriptions
      title={title || undefined}
      layout="vertical"
      size="small"
      column={{ xs: 2, sm: 3, lg: 4 }}
      styles={{
        content: {
          overflowWrap: 'anywhere',
          fontVariantNumeric: 'tabular-nums',
        },
      }}
      items={items.map(([label, value]) => ({
        key: label,
        label,
        children: value ?? '—',
      }))}
    />
  );
}

function TopProcesses({ sort, live }: { sort: 'cpu' | 'mem'; live: boolean }) {
  const list = useQuery({
    queryKey: ['processes', 'top', sort],
    queryFn: ({ signal }) => processes(sort, '', signal, 5),
    enabled: !live,
  });
  const isAdmin = useIsAdmin();
  const terminateButton = useProcessTermination();
  return (
    <>
      <Typography.Text strong>
        {sort === 'cpu' ? 'CPU' : translate('ui.memory')}
        {translate('ui.process_before_occupancy_rate_5')}
      </Typography.Text>
      {list.isLoadingError ? (
        <Alert
          type="error"
          message={translate('ui.process_information_reading_failed')}
        />
      ) : (
        <ContentSizedTable<Process>
          fillColumn="name"
          size="small"
          rowKey={(process) => `${process.pid}:${process.started}`}
          pagination={false}
          loading={list.isPending}
          dataSource={list.data}
          columns={[
            {
              title: translate('ui.process'),
              dataIndex: 'name',
              ellipsis: true,
            },
            ...(sort === 'mem'
              ? [
                  {
                    title: translate('ui.memory'),
                    width: 78,
                    render: (_: unknown, process: Process) =>
                      bytes(process.memoryBytes),
                  },
                ]
              : []),
            {
              title: translate('ui.percentage'),
              width: 64,
              render: (_, process) => number(process[sort], '%'),
            },
            ...(isAdmin
              ? [
                  {
                    title: translate('ui.actions_2'),
                    width: 52,
                    render: (_: unknown, process: Process) =>
                      terminateButton(process),
                  },
                ]
              : []),
          ]}
        />
      )}
    </>
  );
}

function ResourceDetails({
  kind,
  data,
  root,
  live,
}: {
  kind: ResourceKind;
  data: Overview;
  root?: Disk;
  live: boolean;
}) {
  const { cpu, load, mem } = data;
  let content: ReactNode;
  switch (kind) {
    case 'load':
      content = (
        <>
          {fields(translate('ui.average_load'), [
            [translate('ui.recent_1_minute'), number(load?.l1)],
            [translate('ui.recent_5_minutes'), number(load?.l5)],
            [translate('ui.recent_15_minutes'), number(load?.l15)],
          ])}
          <div style={{ fontSize: 13, fontVariantNumeric: 'tabular-nums' }}>
            <Typography.Text type="secondary">
              {translate('ui.activity_process_overall_process')}
            </Typography.Text>
            <Typography.Text>
              {load && (load.procsTotal ?? 0) > 0
                ? `${load.procsRunning ?? 0} / ${load.procsTotal}`
                : '—'}
            </Typography.Text>
          </div>
        </>
      );
      break;
    case 'cpu': {
      const breakdown: [string, string][] = [
        [translate('ui.user_state'), 'user'],
        [translate('ui.kernel_state'), 'system'],
        ['Nice', 'nice'],
        [translate('ui.free'), 'idle'],
        [translate('ui.i_o_waiting'), 'iowait'],
        [translate('ui.hard_interrupt'), 'irq'],
        [translate('ui.soft_break'), 'softirq'],
      ];
      content = (
        <>
          {fields(cpu.model || 'CPU', [
            [translate('ui.physical_core'), cpu.physicalCores],
            [translate('ui.logical_core'), cpu.cores],
            [
              translate('ui.cpu_frequency'),
              cpu.frequencyMHz > 0 ? number(cpu.frequencyMHz, ' MHz') : '—',
            ],
          ])}
          {cpu.perCore?.length
            ? fields(
                translate('ui.core_usage'),
                cpu.perCore.map((core) => [
                  core.name.toUpperCase(),
                  number(core.usage, '%'),
                ]),
              )
            : null}
          {cpu.breakdown
            ? fields(
                translate('ui.cpu_occupation'),
                breakdown.map(([label, key]) => [
                  label,
                  number(cpu.breakdown?.[key], '%'),
                ]),
              )
            : null}
        </>
      );
      break;
    }
    case 'memory':
      content = fields(translate('ui.system_storage'), [
        [translate('ui.total_4'), bytes(mem?.total)],
        [translate('ui.used'), bytes(mem?.used)],
        [translate('ui.free'), bytes(mem?.free)],
        [translate('ui.available'), bytes(mem?.available)],
        [translate('ui.share'), bytes(mem?.shared)],
        [translate('ui.cache'), bytes(mem?.cached)],
        [translate('ui.usage'), number(mem?.usedPercent, '%')],
      ]);
      break;
    case 'disk':
      content = root ? (
        <>
          {fields('', [
            [translate('ui.mount_point'), root.mount],
            [translate('ui.type'), root.fstype],
            [translate('ui.file_system'), root.device || '—'],
          ])}
          {root.inodesTotal > 0 &&
            fields('Inode', [
              [translate('ui.total_2'), root.inodesTotal.toLocaleString()],
              [translate('ui.used'), root.inodesUsed.toLocaleString()],
              [translate('ui.free'), root.inodesFree.toLocaleString()],
              [translate('ui.usage'), number(root.inodesUsedPercent, '%')],
            ])}
          {fields(translate('ui.disk_capacity'), [
            [translate('ui.total_4'), bytes(root.total)],
            [translate('ui.used'), bytes(root.used)],
            [translate('ui.free'), bytes(root.free)],
            [translate('ui.usage'), number(root.usedPercent, '%')],
          ])}
        </>
      ) : (
        <Typography.Text type="secondary">
          {translate('ui.no_root_disk_information_yet_obtained')}
        </Typography.Text>
      );
      break;
  }

  return (
    <Space
      direction="vertical"
      size={SPACING.sm}
      style={{
        width: 'min(352px, calc(100vw - 48px))',
        maxHeight: '52dvh',
        overflow: 'auto',
        overscrollBehavior: 'contain',
      }}
    >
      {content}
      {kind !== 'disk' && (
        <TopProcesses sort={kind === 'memory' ? 'mem' : 'cpu'} live={live} />
      )}
    </Space>
  );
}

export default function ResourcePopover({
  kind,
  title,
  data,
  root,
  live,
  children,
}: {
  kind: ResourceKind;
  title: string;
  data: Overview;
  root?: Disk;
  live: boolean;
  children: ReactNode;
}) {
  return (
    <Popover
      trigger={['hover', 'click']}
      placement="bottom"
      destroyOnHidden
      styles={{ body: { padding: SPACING.sm } }}
      content={
        <ConfigProvider theme={detailsTheme}>
          <ResourceDetails kind={kind} data={data} root={root} live={live} />
        </ConfigProvider>
      }
    >
      <div
        role="group"
        aria-label={translate('ui.details', title)}
        tabIndex={0}
        className="overview-resource-trigger"
      >
        {children}
      </div>
    </Popover>
  );
}
