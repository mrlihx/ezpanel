import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  DatePicker,
  Empty,
  Flex,
  Form,
  InputNumber,
  Modal,
  Row,
  Segmented,
  Skeleton,
  Space,
  Switch,
  Table,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import { RefreshCw } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import {
  getMonitorSites,
  repairMonitorCollection,
  updateMonitorSite,
  type MonitorSiteItem,
} from '../../api/siteMonitor';
import { saveSiteCDN } from '../../api/website';
import { useIsAdmin } from '../../stores/auth';
import { SPACING } from '../../styles/tokens';
import SiteCDNModal from '../website/SiteCDNModal';
import { formatBytes, formatTrafficRate } from './shared';

export default function Sites() {
  const { message } = App.useApp();
  const isAdmin = useIsAdmin();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [page, setPage] = useState(1);
  const [pvOrder, setPVOrder] = useState<'asc' | 'desc'>('desc');
  const [editing, setEditing] = useState<MonitorSiteItem | null>(null);
  const [cdnSetupSiteId, setCDNSetupSiteId] = useState<string>();
  const [form] = Form.useForm();

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['monitor-sites', range, date, page, pvOrder],
    queryFn: ({ signal }) =>
      getMonitorSites(
        {
          range: date ? undefined : range,
          date: date || undefined,
          page,
          page_size: 10,
          pvOrder,
        },
        signal,
      ),
    refetchInterval: 10000,
  });

  const toggleMutation = useMutation({
    mutationFn: ({ siteId, enabled }: { siteId: string; enabled: boolean }) =>
      updateMonitorSite(siteId, { enabled }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['monitor-sites'] });
      void message.success('已更新站点监控状态');
    },
  });

  const cdnMutation = useMutation({
    mutationFn: ({ siteId, enabled }: { siteId: string; enabled: boolean }) =>
      saveSiteCDN(siteId, { enabled }),
    onSuccess: async (_, { siteId }) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['monitor-sites'] }),
        queryClient.invalidateQueries({
          queryKey: ['website-log-cdn', siteId],
        }),
      ]);
      void message.success('已更新 CDN 来源 IP 设置');
    },
    onError: (error) => void message.error(error.message),
  });

  const saveSiteMutation = useMutation({
    mutationFn: (vals: { enabled: boolean; slowThresholdMs: number }) =>
      updateMonitorSite(editing!.siteId, vals),
    onSuccess: () => {
      setEditing(null);
      void queryClient.invalidateQueries({ queryKey: ['monitor-sites'] });
      void message.success('站点监控设置已保存');
    },
  });

  const repairMutation = useMutation({
    mutationFn: repairMonitorCollection,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['monitor-sites'] });
      void message.success('已重载采集引擎并刷新数据');
    },
  });

  const shiftDate = (delta: number) => {
    const base = date ? dayjs(date) : dayjs();
    setDate(base.add(delta, 'day').format('YYYY-MM-DD'));
    setPage(1);
  };

  if (isLoading && !data && page === 1) {
    return <Skeleton active paragraph={{ rows: 8 }} />;
  }

  const summary = data?.summary ?? {
    pv: 0,
    uv: 0,
    ips: 0,
    requests: 0,
    traffic: 0,
    spiders: 0,
    qps: 0,
  };

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={8} wrap>
            <Segmented
              value={date ? '' : range}
              onChange={(v) => {
                setDate('');
                setRange(String(v));
                setPage(1);
              }}
              options={[
                { label: '今日', value: 'today' },
                { label: '昨日', value: 'yesterday' },
                { label: '近7天', value: '7d' },
                { label: '近30天', value: '30d' },
              ]}
            />
            <DatePicker
              value={date ? dayjs(date) : null}
              onChange={(d) => {
                setDate(d ? d.format('YYYY-MM-DD') : '');
                setPage(1);
              }}
              placeholder="指定日期"
            />
            <Button onClick={() => shiftDate(-1)}>前一天</Button>
            <Button onClick={() => shiftDate(1)}>后一天</Button>
          </Space>

          <Space>
            <Button
              type="primary"
              icon={<RefreshCw size={14} />}
              loading={repairMutation.isPending}
              onClick={() => repairMutation.mutate()}
            >
              重载收集引擎
            </Button>
            <Button
              icon={<RefreshCw size={14} />}
              loading={isFetching}
              onClick={() => void refetch()}
            />
          </Space>
        </Flex>
      </Card>

      <Card size="small">
        <Row gutter={[SPACING.md, SPACING.md]}>
          {[
            { label: '浏览量(PV)', val: summary.pv },
            { label: '访客数(UV)', val: summary.uv },
            { label: 'IP数', val: summary.ips },
            { label: '请求', val: summary.requests },
            { label: '流量', val: formatBytes(summary.traffic) },
            { label: '蜘蛛数量', val: summary.spiders },
            { label: 'QPS', val: summary.qps },
          ].map((it) => (
            <Col xs={12} sm={8} md={3} key={it.label}>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {it.label}
              </Typography.Text>
              <div style={{ fontSize: 22, fontWeight: 600, marginTop: 4 }}>
                {it.val}
              </div>
            </Col>
          ))}
        </Row>
      </Card>

      <Card size="small">
        <Table
          rowKey="siteId"
          loading={isLoading}
          dataSource={data?.items ?? []}
          locale={{ emptyText: <Empty description="暂无网站" /> }}
          pagination={{
            current: page,
            pageSize: 10,
            total: data?.total ?? 0,
            showSizeChanger: false,
            showTotal: (t) => `共 ${t} 条`,
          }}
          onChange={(pagination, _, sorter, extra) => {
            if (extra.action === 'sort' && !Array.isArray(sorter)) {
              setPVOrder(sorter.order === 'ascend' ? 'asc' : 'desc');
              setPage(1);
            } else if (extra.action === 'paginate') {
              setPage(pagination.current ?? 1);
            }
          }}
          scroll={{ x: 1070 }}
          columns={[
            {
              title: '网站',
              dataIndex: 'name',
              render: (v: string, row) => (
                <Button
                  type="link"
                  style={{ padding: 0, height: 'auto' }}
                  onClick={() =>
                    navigate(
                      `/site-monitor/overview?siteId=${encodeURIComponent(row.siteId)}&view=chart`,
                    )
                  }
                >
                  {v || row.domains}
                </Button>
              ),
            },
            {
              title: '浏览量',
              dataIndex: 'pv',
              sorter: true,
              sortOrder: pvOrder === 'asc' ? 'ascend' : 'descend',
              sortDirections: ['descend', 'ascend', 'descend'],
            },
            { title: '访客数', dataIndex: 'uv' },
            { title: 'IP数', dataIndex: 'ips' },
            {
              title: '总流量',
              dataIndex: 'traffic',
              render: (v: number) => formatBytes(v),
            },
            {
              title: '实时流量',
              dataIndex: 'realtimeTraffic',
              render: (v: number) => formatTrafficRate(v),
            },
            { title: 'QPS', dataIndex: 'qps' },
            { title: '请求数', dataIndex: 'requests' },
            { title: '慢请求', dataIndex: 'slowRequests' },
            { title: '错误数', dataIndex: 'errors' },
            { title: '蜘蛛数量', dataIndex: 'spiders' },
            {
              title: '状态',
              dataIndex: 'enabled',
              render: (v: boolean, row) => (
                <Switch
                  size="small"
                  checked={v}
                  loading={toggleMutation.isPending}
                  onChange={(checked) =>
                    toggleMutation.mutate({
                      siteId: row.siteId,
                      enabled: checked,
                    })
                  }
                />
              ),
            },
            {
              title: 'CDN 来源 IP',
              width: 110,
              render: (_, row) => (
                <Switch
                  aria-label={`${row.name} CDN 来源 IP`}
                  size="small"
                  checked={row.cdnEnabled}
                  disabled={!isAdmin || cdnMutation.isPending}
                  loading={
                    cdnMutation.isPending &&
                    cdnMutation.variables?.siteId === row.siteId
                  }
                  onChange={(enabled) => {
                    if (enabled && !row.cdnConfigured) {
                      setCDNSetupSiteId(row.siteId);
                      return;
                    }
                    cdnMutation.mutate({ siteId: row.siteId, enabled });
                  }}
                />
              ),
            },
            {
              title: '操作',
              width: 110,
              render: (_, row) => (
                <Space size={8}>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() =>
                      navigate(
                        `/site-monitor/logs?siteId=${encodeURIComponent(row.siteId)}`,
                      )
                    }
                  >
                    日志
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => {
                      setEditing(row);
                      form.setFieldsValue({
                        enabled: row.enabled,
                        slowThresholdMs: row.slowThresholdMs || 1000,
                      });
                    }}
                  >
                    设置
                  </Button>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={!!editing}
        title={`站点监控设置：${editing?.name ?? ''}`}
        onCancel={() => setEditing(null)}
        onOk={() => form.submit()}
        confirmLoading={saveSiteMutation.isPending}
        destroyOnClose
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 8 }}
          wrapperCol={{ span: 16 }}
          onFinish={(vals) => saveSiteMutation.mutate(vals)}
        >
          <Form.Item
            label="启用站点监控"
            name="enabled"
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item label="慢请求阈值 (ms)" name="slowThresholdMs">
            <InputNumber min={50} max={60000} style={{ width: '100%' }} />
          </Form.Item>
        </Form>
      </Modal>
      {isAdmin && cdnSetupSiteId && (
        <SiteCDNModal
          id={cdnSetupSiteId}
          enableOnOpen
          onClose={() => setCDNSetupSiteId(undefined)}
        />
      )}
    </Flex>
  );
}
