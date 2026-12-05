import { t as translate } from '../../i18n';
import {
  Alert,
  Button,
  Descriptions,
  Progress,
  Skeleton,
  Space,
  Table,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  databaseDiagnostics,
  type SlowQueryAnalysis as Analysis,
} from '../../api/database';

const duration = (seconds: number) =>
  seconds >= 1
    ? translate('ui.sec_2', seconds.toFixed(2))
    : translate('ui.milliseconds_2', (seconds * 1000).toFixed(2));

export default function SlowQueryAnalysis({ id }: { id: string }) {
  const query = useQuery({
    queryKey: ['database-instance', 'mysql', id, 'slow-analysis'],
    queryFn: ({ signal }) =>
      databaseDiagnostics<Analysis>('mysql', id, 'slow-analysis', signal),
    refetchOnWindowFocus: false,
    retry: false,
  });
  const analysis = query.data;

  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Button loading={query.isFetching} onClick={() => void query.refetch()}>
        {translate('ui.refresh_analysis')}
      </Button>
      {query.error && (
        <Alert type="error" showIcon message={query.error.message} />
      )}
      {query.isPending && <Skeleton active />}
      {analysis && (
        <>
          <Descriptions
            size="small"
            column={{ xs: 1, sm: 3 }}
            items={[
              {
                label: translate('ui.sample_statement'),
                children: analysis.samples,
              },
              {
                label: translate('ui.statement_type'),
                children: analysis.groups.length,
              },
              {
                label: translate('ui.total_duration'),
                children: duration(analysis.totalSeconds),
              },
            ]}
          />
          <Typography.Text type="secondary">
            {analysis.source === 'FILE'
              ? translate('ui.samples_the_full_statement_at_the_end_of')
              : analysis.source === 'TABLE'
                ? translate('ui.sampling_mysql_slow_logs_for_the_most_recent')
                : translate('ui.the_slow_log_of_the_current_instance_does')}
            {analysis.truncated &&
              translate('ui.sample_range_is_limited_by_size_or_number')}
            {analysis.source !== 'NONE' &&
              translate('ui.the_same_statement_is_combined_and_the_word')}
          </Typography.Text>
          <Table
            size="small"
            rowKey="id"
            scroll={{ x: 730 }}
            dataSource={analysis.groups}
            pagination={{ pageSize: 10, hideOnSinglePage: true }}
            locale={{
              emptyText: translate('ui.no_slow_search_within_sample_range'),
            }}
            columns={[
              {
                title: translate('ui.statement_mode'),
                dataIndex: 'statement',
                width: 300,
                render: (statement: string) => (
                  <Typography.Text
                    code
                    title={statement}
                    style={{ overflowWrap: 'anywhere', whiteSpace: 'normal' }}
                  >
                    {statement}
                  </Typography.Text>
                ),
              },
              {
                title: translate('ui.number_2'),
                dataIndex: 'count',
                sorter: (a, b) => a.count - b.count,
              },
              {
                title: translate('ui.total_duration'),
                dataIndex: 'totalSeconds',
                defaultSortOrder: 'descend',
                sorter: (a, b) => a.totalSeconds - b.totalSeconds,
                render: (seconds: number) => (
                  <div style={{ minWidth: 82 }}>
                    {duration(seconds)}
                    <Progress
                      percent={
                        analysis.totalSeconds > 0
                          ? (seconds / analysis.totalSeconds) * 100
                          : 0
                      }
                      size="small"
                      showInfo={false}
                    />
                  </div>
                ),
              },
              {
                title: translate('ui.average_latency'),
                sorter: (a, b) =>
                  a.totalSeconds / a.count - b.totalSeconds / b.count,
                render: (_, row) => duration(row.totalSeconds / row.count),
              },
              {
                title: translate('ui.max_duration'),
                dataIndex: 'maxSeconds',
                sorter: (a, b) => a.maxSeconds - b.maxSeconds,
                render: duration,
              },
              {
                title: translate('ui.scan_lines'),
                dataIndex: 'rowsExamined',
                sorter: (a, b) => a.rowsExamined - b.rowsExamined,
              },
            ]}
          />
        </>
      )}
    </Space>
  );
}
