import { t as translate } from '../../i18n';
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
      void message.success(translate('ui.site_monitoring_status_updated'));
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
      void message.success(translate('ui.updated_cdn_source_ip_settings'));
    },
    onError: (error) => void message.error(error.message),
  });

  const saveSiteMutation = useMutation({
    mutationFn: (vals: { enabled: boolean; slowThresholdMs: number }) =>
      updateMonitorSite(editing!.siteId, vals),
    onSuccess: () => {
      setEditing(null);
      void queryClient.invalidateQueries({ queryKey: ['monitor-sites'] });
      void message.success(translate('ui.site_monitoring_settings_saved'));
    },
  });

  const repairMutation = useMutation({
    mutationFn: repairMonitorCollection,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['monitor-sites'] });
      void message.success(translate('ui.reloading_and_updating_of_data'));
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
                { label: translate('ui.today'), value: 'today' },
                { label: translate('ui.yesterday'), value: 'yesterday' },
                { label: translate('ui.almost_seven_days'), value: '7d' },
                { label: translate('ui.almost_30_days'), value: '30d' },
              ]}
            />
            <DatePicker
              value={date ? dayjs(date) : null}
              onChange={(d) => {
                setDate(d ? d.format('YYYY-MM-DD') : '');
                setPage(1);
              }}
              placeholder={translate('ui.specific_date')}
            />
            <Button onClick={() => shiftDate(-1)}>
              {translate('ui.the_day_before')}
            </Button>
            <Button onClick={() => shiftDate(1)}>
              {translate('ui.the_day_after_that')}
            </Button>
          </Space>

          <Space>
            <Button
              type="primary"
              icon={<RefreshCw size={14} />}
              loading={repairMutation.isPending}
              onClick={() => repairMutation.mutate()}
            >
              {translate('ui.reload_collection_engine')}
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
            { label: translate('ui.browser_pv'), val: summary.pv },
            { label: translate('ui.number_of_visitors_uv'), val: summary.uv },
            { label: translate('ui.number_of_ip'), val: summary.ips },
            { label: translate('ui.request'), val: summary.requests },
            {
              label: translate('ui.traffic'),
              val: formatBytes(summary.traffic),
            },
            { label: translate('ui.number_of_spiders'), val: summary.spiders },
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
          dataSource={data?.list ?? []}
          locale={{
            emptyText: (
              <Empty
                description={translate('ui.no_website_available_at_this_time')}
              />
            ),
          }}
          pagination={{
            current: page,
            pageSize: 10,
            total: data?.total ?? 0,
            showSizeChanger: false,
            showTotal: (t) => translate('ui.entries', t),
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
              title: translate('ui.websites'),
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
              title: translate('ui.browse'),
              dataIndex: 'pv',
              sorter: true,
              sortOrder: pvOrder === 'asc' ? 'ascend' : 'descend',
              sortDirections: ['descend', 'ascend', 'descend'],
            },
            { title: translate('ui.number_of_visitors'), dataIndex: 'uv' },
            { title: translate('ui.number_of_ip'), dataIndex: 'ips' },
            {
              title: translate('ui.total_flows'),
              dataIndex: 'traffic',
              render: (v: number) => formatBytes(v),
            },
            {
              title: translate('ui.real_time_flows'),
              dataIndex: 'realtimeTraffic',
              render: (v: number) => formatTrafficRate(v),
            },
            { title: 'QPS', dataIndex: 'qps' },
            { title: translate('ui.number_requested'), dataIndex: 'requests' },
            { title: translate('ui.slow_request'), dataIndex: 'slowRequests' },
            { title: translate('ui.errors'), dataIndex: 'errors' },
            { title: translate('ui.number_of_spiders'), dataIndex: 'spiders' },
            {
              title: translate('ui.status_3'),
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
              title: translate('ui.cdn_source_ip'),
              width: 110,
              render: (_, row) => (
                <Switch
                  aria-label={translate('ui.cdn_source_ip_2', row.name)}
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
              title: translate('ui.actions_2'),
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
                    {translate('ui.logs')}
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
                    {translate('ui.settings_2')}
                  </Button>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={!!editing}
        title={translate('ui.site_monitoring_settings', editing?.name ?? '')}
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
            label={translate('ui.enable_site_monitoring')}
            name="enabled"
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            label={translate('ui.slow_request_threshold_ms')}
            name="slowThresholdMs"
          >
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
