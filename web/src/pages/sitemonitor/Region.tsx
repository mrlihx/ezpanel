import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Row,
  Segmented,
  Skeleton,
  Space,
  Table,
  Tabs,
  Typography,
  theme,
} from 'antd';
import * as echarts from 'echarts/core';
import { MapChart } from 'echarts/charts';
import { TooltipComponent, VisualMapComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import { RefreshCw } from 'lucide-react';
import { getMonitorRegion } from '../../api/siteMonitor';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import {
  QuickRangeBar,
  SiteSelect,
  formatBytes,
  loadAndRegisterMap,
  toMapCountry,
  toMapProvince,
} from './shared';

echarts.use([MapChart, TooltipComponent, VisualMapComponent, CanvasRenderer]);

export default function Region() {
  const { token } = theme.useToken();
  const [siteId, setSiteId] = useState('');
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [scope, setScope] = useState<'china' | 'world'>('china');
  const [metric, setMetric] = useState<'requests' | 'ips'>('requests');
  const [rightTab, setRightTab] = useState('ips');
  const [loadedMaps, setLoadedMaps] = useState<{
    china: boolean;
    world: boolean;
  }>({ china: false, world: false });
  const mapReady = loadedMaps[scope];

  useEffect(() => {
    if (loadedMaps[scope]) return;
    let active = true;
    void loadAndRegisterMap(echarts as never, scope).then(() => {
      if (active) {
        setLoadedMaps((prev) => ({ ...prev, [scope]: true }));
      }
    });
    return () => {
      active = false;
    };
  }, [scope, loadedMaps]);

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['monitor-region', siteId, range, date],
    queryFn: () =>
      getMonitorRegion({
        siteId: siteId || undefined,
        range: date ? undefined : range,
        date: date || undefined,
      }),
    placeholderData: (prev) => prev,
  });

  const mapData = useMemo(() => {
    if (!data) return [];
    if (scope === 'china') {
      return (data.provinces ?? []).map((p) => ({
        name: toMapProvince(p.name),
        value: metric === 'ips' ? p.ips : p.requests,
      }));
    }
    return (data.countries ?? []).map((c) => ({
      name: toMapCountry(c.name),
      value: metric === 'ips' ? c.ips : c.requests,
    }));
  }, [data, scope, metric]);

  const maxVal = useMemo(() => {
    let max = 10;
    for (const item of mapData) {
      if (item.value > max) max = item.value;
    }
    return max;
  }, [mapData]);

  if (isLoading && !data) {
    return <Skeleton active paragraph={{ rows: 10 }} />;
  }

  const mapOption = {
    tooltip: {
      trigger: 'item',
      formatter: (p: { name: string; value?: number }) =>
        `${p.name}: ${Number.isFinite(p.value) ? p.value : 0}`,
    },
    visualMap: {
      min: 0,
      max: maxVal,
      left: 10,
      bottom: 10,
      text: ['高', '低'],
      calculable: false,
      inRange: {
        color: ['#e5e7eb', '#86efac', '#16a34a'],
      },
      textStyle: { color: token.colorTextSecondary },
    },
    series: [
      {
        name: metric === 'ips' ? '请求IP数' : '请求次数',
        type: 'map',
        map: scope,
        roam: true,
        label: { show: false },
        emphasis: {
          label: { show: true, color: '#14532d' },
          itemStyle: { areaColor: '#22c55e' },
        },
        data: mapData,
      },
    ],
  };

  const geoColumns = [
    { title: '名称', dataIndex: 'name', ellipsis: true },
    {
      title: '请求数',
      dataIndex: 'requests',
      width: 90,
      sorter: (a: { requests: number }, b: { requests: number }) =>
        a.requests - b.requests,
    },
    { title: 'IP数', dataIndex: 'ips', width: 70 },
    {
      title: '流量',
      dataIndex: 'traffic',
      width: 95,
      render: (v: number) => formatBytes(v),
    },
  ];

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={16} wrap>
            <SiteSelect value={siteId} onChange={setSiteId} />
            <QuickRangeBar
              range={range}
              onRangeChange={setRange}
              dateValue={date}
              onDateChange={setDate}
            />
          </Space>
          <Button
            icon={<RefreshCw size={14} />}
            loading={isFetching}
            onClick={() => void refetch()}
          />
        </Flex>
      </Card>

      <Row gutter={[SPACING.md, SPACING.md]}>
        <Col xs={24} lg={14}>
          <Card size="small">
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{ marginBottom: 8 }}
            >
              <Segmented
                value={scope}
                onChange={(v) => setScope(v as 'china' | 'world')}
                options={[
                  { label: '世界', value: 'world' },
                  { label: '中国', value: 'china' },
                ]}
              />
              <Segmented
                value={metric}
                onChange={(v) => setMetric(v as 'requests' | 'ips')}
                options={[
                  { label: '请求次数', value: 'requests' },
                  { label: '请求IP数', value: 'ips' },
                ]}
              />
            </Flex>
            {mapReady ? (
              <ReactECharts
                echarts={echarts}
                option={mapOption}
                notMerge
                style={{ height: 480 }}
              />
            ) : (
              <Skeleton active paragraph={{ rows: 10 }} />
            )}
          </Card>
        </Col>

        <Col xs={24} lg={10}>
          <Card size="small" style={{ height: '100%' }}>
            <Tabs
              activeKey={rightTab}
              onChange={setRightTab}
              items={[
                {
                  key: 'ips',
                  label: 'IP统计',
                  children: (
                    <Table
                      size="small"
                      rowKey="ip"
                      dataSource={data?.ips ?? []}
                      pagination={{ pageSize: 10, simple: true }}
                      locale={{
                        emptyText: <Empty description="暂无IP统计数据" />,
                      }}
                      columns={[
                        {
                          title: 'IP',
                          dataIndex: 'ip',
                          render: (v: string) => (
                            <Typography.Text style={{ fontFamily: MONO_FONT }}>
                              {v}
                            </Typography.Text>
                          ),
                        },
                        {
                          title: '流量',
                          dataIndex: 'traffic',
                          width: 88,
                          render: (v: number) => formatBytes(v),
                        },
                        {
                          title: '归属地',
                          dataIndex: 'region',
                          ellipsis: true,
                        },
                        {
                          title: '请求数',
                          dataIndex: 'requests',
                          width: 72,
                          align: 'right',
                        },
                      ]}
                    />
                  ),
                },
                {
                  key: 'provinces',
                  label: '中国省份统计',
                  children: (
                    <Table
                      size="small"
                      rowKey="name"
                      dataSource={data?.provinces ?? []}
                      pagination={{ pageSize: 10, simple: true }}
                      locale={{ emptyText: <Empty description="暂无数据" /> }}
                      columns={geoColumns}
                    />
                  ),
                },
                {
                  key: 'isps',
                  label: '运营商统计',
                  children: (
                    <Table
                      size="small"
                      rowKey="name"
                      dataSource={data?.isps ?? []}
                      pagination={{ pageSize: 10, simple: true }}
                      locale={{ emptyText: <Empty description="暂无数据" /> }}
                      columns={geoColumns}
                    />
                  ),
                },
                {
                  key: 'areas',
                  label: '地区统计',
                  children: (
                    <Table
                      size="small"
                      rowKey="name"
                      dataSource={data?.areas ?? []}
                      pagination={{ pageSize: 10, simple: true }}
                      locale={{ emptyText: <Empty description="暂无数据" /> }}
                      columns={geoColumns}
                    />
                  ),
                },
              ]}
            />
          </Card>
        </Col>
      </Row>
    </Flex>
  );
}
