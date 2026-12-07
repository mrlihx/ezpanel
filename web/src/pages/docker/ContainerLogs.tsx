import { t as translate } from '../../i18n';
import LogText from '../../components/LogText';
import { useState } from 'react';
import {
  Alert,
  Button,
  DatePicker,
  Flex,
  Radio,
  Skeleton,
  Space,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import type { Dayjs } from 'dayjs';
import { request } from '../../api/client';
import { SPACING } from '../../styles/tokens';
import { saveBlob } from '../../utils/download';

export default function ContainerLogs({
  id,
  name,
}: {
  id: string;
  name: string;
}) {
  const [period, setPeriod] = useState('3');
  const [range, setRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);
  const [clearedAt, setClearedAt] = useState(0);
  const logs = useQuery({
    queryKey: [
      'docker-logs',
      id,
      period,
      range?.[0]?.unix(),
      range?.[1]?.unix(),
      clearedAt,
    ],
    enabled: period !== 'custom' || Boolean(range?.[0] && range[1]),
    queryFn: ({ signal }) => {
      const from =
        period === 'custom'
          ? range?.[0]?.unix()
          : period === 'all'
            ? 0
            : Math.floor(Date.now() / 1000) - Number(period) * 86400;
      return request<{ content: string }>(`/api/docker/containers/${id}/logs`, {
        params: {
          since: Math.max(from ?? 0, clearedAt),
          until: period === 'custom' ? range?.[1]?.unix() : undefined,
        },
        signal,
        silentError: true,
      });
    },
  });
  const choose = (value: string) => {
    setPeriod(value);
    setClearedAt(0);
  };
  return (
    <Flex vertical gap={SPACING.md} className="docker-container-log-panel">
      <Flex justify="space-between" gap={SPACING.md} wrap>
        <Space wrap>
          <Button
            loading={logs.isFetching}
            disabled={period === 'custom' && !range}
            onClick={() => void logs.refetch()}
          >
            {translate('ui.refresh_logs')}
          </Button>
          <Button
            disabled={!logs.data?.content}
            onClick={() =>
              saveBlob(
                logs.data?.content ?? '',
                `${name.replace(/^\//, '')}.log`,
              )
            }
          >
            {translate('ui.download_log')}
          </Button>
          <Button
            disabled={!logs.data?.content}
            onClick={() => {
              setPeriod('all');
              setClearedAt(Math.ceil(Date.now() / 1000));
            }}
          >
            {translate('ui.empty_display')}
          </Button>
        </Space>
        <Radio.Group
          value={period}
          onChange={(event) => choose(event.target.value)}
          optionType="button"
          options={[
            { label: translate('ui.last_3_days'), value: '3' },
            { label: translate('ui.last_7_days_2'), value: '7' },
            { label: translate('ui.all_2'), value: 'all' },
            { label: translate('ui.custom'), value: 'custom' },
          ]}
        />
      </Flex>
      {period === 'custom' && (
        <DatePicker.RangePicker showTime value={range} onChange={setRange} />
      )}
      {logs.error && <Alert type="error" message={logs.error.message} />}
      {logs.isLoading ? (
        <Skeleton active />
      ) : (
        <LogText className="docker-container-log">
          {logs.data?.content || translate('ui.no_logs')}
        </LogText>
      )}
      <Typography.Text type="secondary">
        {translate('ui.shows_each_of_the_most_recent_lines_in')}
      </Typography.Text>
    </Flex>
  );
}
