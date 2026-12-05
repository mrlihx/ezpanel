import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Row,
  Skeleton,
  Table,
  theme,
} from 'antd';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import { RefreshCw } from 'lucide-react';
import { getMonitorStatusCodes } from '../../api/siteMonitor';
import { SPACING } from '../../styles/tokens';
import { SiteSelect } from './shared';

echarts.use([
  LineChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

export default function StatusCodes() {
  const { token } = theme.useToken();
  const [siteId, setSiteId] = useState('');

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['monitor-status-codes', siteId],
    queryFn: () =>
      getMonitorStatusCodes({ siteId: siteId || undefined, days: 30 }),
    placeholderData: (prev) => prev,
  });

  if (isLoading && !data) {
    return <Skeleton active paragraph={{ rows: 10 }} />;
  }

  const totalOption = {
    tooltip: { trigger: 'axis' },
    grid: { left: 44, right: 16, top: 20, bottom: 26 },
    xAxis: {
      type: 'category',
      data: data?.dates ?? [],
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
    },
    yAxis: { type: 'value', minInterval: 1 },
    series: [
      {
        name: t('ui.total_requests'),
        type: 'line',
        smooth: true,
        itemStyle: { color: '#38bdf8' },
        areaStyle: { opacity: 0.35 },
        data: data?.totalSeries ?? [],
      },
    ],
  };

  const errorCodes = data?.errorCodes ?? ['499', '500', '502', '504'];
  const errOption = {
    tooltip: { trigger: 'axis' },
    legend: { top: 0 },
    grid: { left: 40, right: 16, top: 34, bottom: 26 },
    xAxis: {
      type: 'category',
      data: data?.dates ?? [],
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
    },
    yAxis: { type: 'value', minInterval: 1 },
    series: errorCodes.map((ec) => ({
      name: ec,
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: data?.errorSeries?.[ec] ?? [],
    })),
  };

  const codes = data?.codes ?? [200, 304];

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center">
          <SiteSelect value={siteId} onChange={setSiteId} />
          <Button
            icon={<RefreshCw size={14} />}
            loading={isFetching}
            onClick={() => void refetch()}
          />
        </Flex>
      </Card>

      <Card size="small">
        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={16}>
            <ReactECharts
              echarts={echarts}
              option={totalOption}
              style={{ height: 220 }}
            />
          </Col>
          <Col xs={24} lg={8}>
            <ReactECharts
              echarts={echarts}
              option={errOption}
              style={{ height: 220 }}
            />
          </Col>
        </Row>
      </Card>

      <Card size="small">
        <Table
          size="small"
          rowKey="date"
          dataSource={data?.rows ?? []}
          pagination={{ pageSize: 10 }}
          scroll={{ x: 'max-content' }}
          locale={{
            emptyText: (
              <Empty description={translate('ui.no_status_code_for_now')} />
            ),
          }}
          columns={[
            {
              title: translate('ui.date'),
              dataIndex: 'date',
              width: 115,
              fixed: 'left',
            },
            ...codes.map((c) => ({
              title: String(c),
              dataIndex: String(c),
              width: 80,
            })),
          ]}
        />
      </Card>
    </Flex>
  );
}
