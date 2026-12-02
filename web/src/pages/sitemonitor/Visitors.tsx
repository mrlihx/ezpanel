import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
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
import { SiteSelect } from './shared';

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

  const { data, isFetching, refetch } = useQuery({
    queryKey: [
      'monitor-visitors',
      siteId,
      date,
      entryUrl,
      advFilter,
      page,
      pageSize,
    ],
    queryFn: () =>
      getMonitorVisitors({
        siteId: siteId || undefined,
        date,
        entryUrl: entryUrl || undefined,
        exitUrl: advFilter.exitUrl || undefined,
        referer: advFilter.referer || undefined,
        browseUrl: advFilter.browseUrl || undefined,
        region: advFilter.region || undefined,
        minViews: advFilter.minViews,
        page,
        pageSize,
      }),
    placeholderData: (prev) => prev,
  });

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={12} wrap>
            <SiteSelect value={siteId} onChange={setSiteId} />
            <Space size={6}>
              <Typography.Text type="secondary">时间：</Typography.Text>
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
            <Typography.Text type="secondary">入口URL：</Typography.Text>
            <Input
              value={entryUrl}
              onChange={(e) => setEntryUrl(e.target.value)}
              placeholder="示例：/index.html"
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
              搜索
            </Button>
            <Button
              type="link"
              onClick={() => {
                advForm.setFieldsValue(advFilter);
                setAdvOpen(true);
              }}
            >
              高级搜索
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
        <Table
          rowKey="id"
          dataSource={data?.items ?? []}
          locale={{ emptyText: <Empty description="暂无访客分析数据" /> }}
          pagination={{
            current: page,
            pageSize,
            total: data?.total ?? 0,
            showSizeChanger: true,
            pageSizeOptions: ['13', '20', '50'],
            showTotal: (t) => `共 ${t} 条`,
            onChange: (p, ps) => {
              setPage(p);
              setPageSize(ps);
            },
          }}
          columns={[
            {
              title: '时间',
              dataIndex: 'startedAt',
              width: 190,
              render: (v: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss')}
                </span>
              ),
            },
            { title: '地区', dataIndex: 'region', width: 150, ellipsis: true },
            { title: '入口URL', dataIndex: 'entryUrl', ellipsis: true },
            {
              title: '最后访问',
              dataIndex: 'lastSeenAt',
              width: 190,
              render: (v: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss')}
                </span>
              ),
            },
            {
              title: '来源',
              dataIndex: 'referer',
              ellipsis: true,
              render: (v: string) => v || '直接访问',
            },
            {
              title: '状态',
              dataIndex: 'status',
              width: 80,
              render: (v: number) => (
                <Tag color={v >= 400 ? 'red' : 'success'}>{v}</Tag>
              ),
            },
            {
              title: '停留时长',
              dataIndex: 'durationSec',
              width: 96,
              render: (v: number) => `${v}s`,
            },
            { title: '浏览数', dataIndex: 'pageViews', width: 80 },
            {
              title: '操作',
              width: 80,
              render: (_, row) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() => setDetail(row)}
                >
                  详情
                </Button>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={advOpen}
        title="高级搜索"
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
          <Form.Item label="跳出URL" name="exitUrl">
            <Input placeholder="示例：/index.html" allowClear />
          </Form.Item>
          <Form.Item label="来源(Referer)" name="referer">
            <Input placeholder="示例：baidu" allowClear />
          </Form.Item>
          <Form.Item label="浏览URL" name="browseUrl">
            <Input placeholder="/index.html" allowClear />
          </Form.Item>
          <Form.Item label="访客地区" name="region">
            <Input placeholder="示例：北京" allowClear />
          </Form.Item>
          <Form.Item label="浏览数大于" name="minViews">
            <InputNumber
              min={1}
              placeholder="默认大于1"
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!detail}
        title="访客会话详情"
        footer={null}
        onCancel={() => setDetail(null)}
      >
        {detail && (
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="访客 IP">
              <Typography.Text style={{ fontFamily: MONO_FONT }}>
                {detail.ip}
              </Typography.Text>
            </Descriptions.Item>
            <Descriptions.Item label="地区">
              {detail.region || '未知'}
            </Descriptions.Item>
            <Descriptions.Item label="入口 URL">
              {detail.entryUrl}
            </Descriptions.Item>
            <Descriptions.Item label="最后访问 URL">
              {detail.lastUrl}
            </Descriptions.Item>
            <Descriptions.Item label="来源">
              {detail.referer || '直接访问'}
            </Descriptions.Item>
            <Descriptions.Item label="浏览页数">
              {detail.pageViews}
            </Descriptions.Item>
            <Descriptions.Item label="停留时长">
              {detail.durationSec} 秒
            </Descriptions.Item>
          </Descriptions>
        )}
      </Modal>
    </Flex>
  );
}
