import { t as translate } from '../../i18n';
import { monitorLabel } from '../../i18n/monitor';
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
import { LineChart, PieChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import { RefreshCw } from 'lucide-react';
import { getMonitorClients } from '../../api/siteMonitor';
import { SPACING } from '../../styles/tokens';
import { SiteSelect } from './shared';

echarts.use([
  LineChart,
  PieChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

export default function Clients() {
  const { token } = theme.useToken();
  const [siteId, setSiteId] = useState('');

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['monitor-clients', siteId],
    queryFn: () => getMonitorClients({ siteId: siteId || undefined, days: 8 }),
    placeholderData: (prev) => prev,
  });

  if (isLoading && !data) {
    return <Skeleton active paragraph={{ rows: 10 }} />;
  }

  const clientTypes = data?.clientTypes ?? [];
  const totals = data?.totals ?? {};
  const pieOption = {
    tooltip: { trigger: 'item' },
    title: {
      text: String(data?.total ?? 0),
      subtext: translate('ui.total_requests'),
      left: 'center',
      top: '38%',
      textStyle: { fontSize: 18, fontWeight: 700, color: token.colorText },
      subtextStyle: { fontSize: 12, color: token.colorTextSecondary },
    },
    series: [
      {
        type: 'pie',
        radius: ['52%', '74%'],
        label: { formatter: '{b}\n{d}%', fontSize: 11 },
        data: clientTypes
          .filter((ct) => (totals[ct] ?? 0) > 0)
          .map((ct) => ({ name: monitorLabel(ct), value: totals[ct] ?? 0 })),
      },
    ],
  };

  const lineOption = {
    tooltip: { trigger: 'axis' },
    legend: {
      top: 0,
      textStyle: { color: token.colorTextSecondary, fontSize: 11 },
    },
    grid: { left: 42, right: 16, top: 52, bottom: 26 },
    xAxis: { type: 'category', data: data?.dates ?? [] },
    yAxis: { type: 'value', minInterval: 1 },
    series: clientTypes.map((ct) => ({
      name: monitorLabel(ct),
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: data?.series?.[ct] ?? [],
    })),
  };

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
        <Row gutter={[SPACING.md, SPACING.md]} align="middle">
          <Col xs={24} lg={7}>
            <ReactECharts
              echarts={echarts}
              option={pieOption}
              style={{ height: 220 }}
            />
          </Col>
          <Col xs={24} lg={17}>
            <ReactECharts
              echarts={echarts}
              option={lineOption}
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
          pagination={false}
          scroll={{ x: 1100 }}
          locale={{
            emptyText: (
              <Empty
                description={translate('ui.no_client_statistics_available')}
              />
            ),
          }}
          columns={[
            {
              title: translate('ui.date'),
              dataIndex: 'date',
              width: 115,
              fixed: 'left',
            },
            ...clientTypes.map((ct) => ({
              title: monitorLabel(ct),
              dataIndex: ct,
              width: 68,
            })),
          ]}
        />
      </Card>
    </Flex>
  );
}
