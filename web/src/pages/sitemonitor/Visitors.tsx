import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Card,
  DatePicker,
  Descriptions,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import { RefreshCw } from 'lucide-react';
import {
  getMonitorVisitors,
  type MonitorVisitorItem,
} from '../../api/siteMonitor';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { regionLabel, SiteSelect } from './shared';

export default function Visitors() {
  const [siteId, setSiteId] = useState('');
  const [date, setDate] = useState(dayjs().format('YYYY-MM-DD'));
  const [entryUrl, setEntryUrl] = useState('');
  const [advOpen, setAdvOpen] = useState(false);
  const [advFilter, setAdvFilter] = useState<{
    exitUrl?: string;
    referer?: string;
    browseUrl?: string;
    region?: string;
    minViews?: number;
  }>({});
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(13);
  const [detail, setDetail] = useState<MonitorVisitorItem | null>(null);
  const [advForm] = Form.useForm();

  const { data, error, isPending, isFetching, refetch } = useQuery({
    queryKey: [
      'monitor-visitors',
      siteId,
      date,
      entryUrl,
      advFilter,
      page,
      pageSize,
    ],
    queryFn: ({ signal }) =>
      getMonitorVisitors(
        {
          siteId: siteId || undefined,
          date,
          entryUrl: entryUrl || undefined,
          exitUrl: advFilter.exitUrl || undefined,
          referer: advFilter.referer || undefined,
          browseUrl: advFilter.browseUrl || undefined,
          region: advFilter.region || undefined,
          minViews: advFilter.minViews,
          page,
          page_size: pageSize,
        },
        signal,
      ),
    placeholderData: (prev) => prev,
  });

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={12} wrap>
            <SiteSelect value={siteId} onChange={setSiteId} />
            <Space size={6}>
              <Typography.Text type="secondary">
                {translate('ui.time_3')}
              </Typography.Text>
              <DatePicker
                allowClear={false}
                value={dayjs(date)}
                onChange={(d) => {
                  if (d) {
                    setDate(d.format('YYYY-MM-DD'));
                    setPage(1);
                  }
                }}
              />
            </Space>
          </Space>

          <Space size={8} wrap>
            <Typography.Text type="secondary">
              {translate('ui.entry_url')}
            </Typography.Text>
            <Input
              value={entryUrl}
              onChange={(e) => setEntryUrl(e.target.value)}
              placeholder={translate('ui.example_index_html')}
              style={{ width: 220 }}
              allowClear
            />
            <Button
              loading={isFetching}
              onClick={() => {
                setPage(1);
                void refetch();
              }}
            >
              {translate('ui.search_2')}
            </Button>
            <Button
              type="link"
              onClick={() => {
                advForm.setFieldsValue(advFilter);
                setAdvOpen(true);
              }}
            >
              {translate('ui.advanced_search')}
            </Button>
            <Button
              icon={<RefreshCw size={14} />}
              loading={isFetching}
              onClick={() => void refetch()}
            />
          </Space>
        </Flex>
      </Card>

      {error && <Alert type="error" showIcon message={error.message} />}
      <Card size="small">
        <Table
          rowKey="id"
          loading={isPending}
          dataSource={data?.list ?? []}
          locale={{
            emptyText: error ? null : (
              <Empty
                description={translate('ui.no_data_available_for_visitors')}
              />
            ),
          }}
          pagination={{
            current: page,
            pageSize,
            total: data?.total ?? 0,
            showSizeChanger: true,
            pageSizeOptions: ['13', '20', '50'],
            showTotal: (t) => translate('ui.entries', t),
            onChange: (p, ps) => {
              setPage(p);
              setPageSize(ps);
            },
          }}
          columns={[
            {
              title: translate('ui.time_2'),
              dataIndex: 'startedAt',
              width: 190,
              render: (v: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss')}
                </span>
              ),
            },
            {
              title: translate('ui.region'),
              dataIndex: 'region',
              render: regionLabel,
              width: 150,
              ellipsis: true,
            },
            {
              title: translate('ui.enter_url_2'),
              dataIndex: 'entryUrl',
              ellipsis: true,
            },
            {
              title: translate('ui.final_visit'),
              dataIndex: 'lastSeenAt',
              width: 190,
              render: (v: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss')}
                </span>
              ),
            },
            {
              title: translate('ui.source'),
              dataIndex: 'referer',
              ellipsis: true,
              render: (v: string) => v || translate('ui.direct_access'),
            },
            {
              title: translate('ui.status_3'),
              dataIndex: 'status',
              width: 80,
              render: (v: number) => (
                <Tag color={v >= 400 ? 'red' : 'success'}>{v}</Tag>
              ),
            },
            {
              title: translate('ui.length_of_stay'),
              dataIndex: 'durationSec',
              width: 96,
              render: (v: number) => `${v}s`,
            },
            {
              title: translate('ui.number_of_views'),
              dataIndex: 'pageViews',
              width: 80,
            },
            {
              title: translate('ui.actions_2'),
              width: 80,
              render: (_, row) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() => setDetail(row)}
                >
                  {translate('ui.details_2')}
                </Button>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={advOpen}
        title={translate('ui.advanced_search')}
        onCancel={() => setAdvOpen(false)}
        onOk={() => advForm.submit()}
        destroyOnClose
      >
        <Form
          form={advForm}
          layout="horizontal"
          labelCol={{ span: 7 }}
          wrapperCol={{ span: 17 }}
          onFinish={(vals) => {
            setAdvFilter(vals);
            setPage(1);
            setAdvOpen(false);
          }}
        >
          <Form.Item label={translate('ui.jumping_url')} name="exitUrl">
            <Input
              placeholder={translate('ui.example_index_html')}
              allowClear
            />
          </Form.Item>
          <Form.Item label={translate('ui.source_2')} name="referer">
            <Input placeholder={translate('ui.example_baidu')} allowClear />
          </Form.Item>
          <Form.Item label={translate('ui.browse_urls')} name="browseUrl">
            <Input placeholder="/index.html" allowClear />
          </Form.Item>
          <Form.Item label={translate('ui.visitors_area')} name="region">
            <Input placeholder={translate('ui.example_beijing')} allowClear />
          </Form.Item>
          <Form.Item label={translate('ui.more_views_than')} name="minViews">
            <InputNumber
              min={1}
              placeholder={translate('ui.default_greater_than_1')}
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!detail}
        title={translate('ui.visitors_session_details')}
        footer={null}
        onCancel={() => setDetail(null)}
      >
        {detail && (
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label={translate('ui.visitors_ip')}>
              <Typography.Text style={{ fontFamily: MONO_FONT }}>
                {detail.ip}
              </Typography.Text>
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.region')}>
              {regionLabel(detail.region) || translate('ui.unknown')}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.enter_url')}>
              {detail.entryUrl}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.last_access_url')}>
              {detail.lastUrl}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.source')}>
              {detail.referer || translate('ui.direct_access')}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.browse_pages')}>
              {detail.pageViews}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.length_of_stay')}>
              {detail.durationSec}
              {translate('ui.sec')}
            </Descriptions.Item>
          </Descriptions>
        )}
      </Modal>
    </Flex>
  );
}
