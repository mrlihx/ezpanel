import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Button, Flex, Input, Segmented, Tag } from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  alertChannelName,
  alertLogs,
  alertRules,
  type AlertLog,
  type AlertLogStatus,
} from '../../api/alerts';
import ContentSizedTable from '../../components/ContentSizedTable';
import { SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

export default function AlertLogs({
  ruleId,
  clearRule,
}: {
  ruleId?: string;
  clearRule: () => void;
}) {
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [keyword, setKeyword] = useState('');
  const [status, setStatus] = useState<AlertLogStatus>();
  const filter = { page, page_size: size, keyword, status, ruleId };
  const logs = useQuery({
    queryKey: ['settings-alerts', 'logs', filter],
    queryFn: () => alertLogs(filter),
  });
  const rules = useQuery({
    queryKey: ['settings-alerts', 'rules', 'id', ruleId],
    queryFn: ({ signal }) => alertRules({ id: ruleId }, signal),
    enabled: !!ruleId,
  });
  const ruleName = rules.data?.list.find((row) => row.id === ruleId)?.title;
  return (
    <Flex vertical gap={SPACING.lg}>
      <Flex wrap gap={SPACING.md} justify="space-between">
        <Flex align="center" wrap gap={SPACING.sm}>
          <Button onClick={() => void logs.refetch()} loading={logs.isFetching}>
            {translate('ui.refresh_logs')}
          </Button>
          {ruleId && (
            <Tag closable onClose={clearRule}>
              {ruleName ?? translate('ui.task_assignment')}
            </Tag>
          )}
        </Flex>
        <Flex wrap gap={SPACING.sm}>
          <Segmented<AlertLogStatus | 'all'>
            aria-label={translate('ui.send_results')}
            value={status ?? 'all'}
            options={[
              { value: 'all', label: translate('ui.all_2') },
              { value: 'success', label: translate('ui.sent_successfully') },
              { value: 'failed', label: translate('ui.sending_failed') },
            ]}
            onChange={(value) => {
              setPage(1);
              setStatus(value === 'all' ? undefined : value);
            }}
          />
          <Input.Search
            aria-label={translate('ui.search_alert_logs')}
            placeholder={translate(
              'ui.name_of_task_channel_or_cause_of_failure',
            )}
            allowClear
            style={{ width: 240, maxWidth: '100%' }}
            onSearch={(value) => {
              setPage(1);
              setKeyword(value.trim());
            }}
          />
        </Flex>
      </Flex>
      {logs.error && (
        <Alert type="error" showIcon message={logs.error.message} />
      )}
      <ContentSizedTable<AlertLog>
        fillColumn="error"
        rowKey="id"
        size="middle"
        loading={logs.isLoading}
        dataSource={logs.data?.list}
        locale={{
          emptyText:
            status || keyword
              ? translate('ui.no_eligible_alarm_log')
              : translate('ui.i_m_not_going_to_call_the_alarm'),
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: logs.data?.total ?? 0,
          showSizeChanger: true,
          onChange: (nextPage, nextSize) => {
            setPage(nextSize === size ? nextPage : 1);
            setSize(nextSize);
          },
        }}
        columns={[
          {
            title: translate('ui.send_time'),
            dataIndex: 'createdAt',
            render: formatTime,
          },
          { title: translate('ui.task_name'), dataIndex: 'title' },
          {
            title: translate('ui.the_police_channel'),
            dataIndex: 'channelName',
            render: (_, row) =>
              `${row.channelName}（${alertChannelName(row.kind)}）`,
          },
          {
            title: translate('ui.send_results'),
            dataIndex: 'success',
            render: (success: boolean) => (
              <Tag color={success ? 'success' : 'error'}>
                {success ? translate('ui.success') : translate('ui.failed')}
              </Tag>
            ),
          },
          {
            title: translate('ui.reason_for_failure'),
            dataIndex: 'error',
            render: (error?: string) => error || '—',
          },
        ]}
      />
    </Flex>
  );
}
