import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Row,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
} from 'antd';
import { Plus, RefreshCw } from 'lucide-react';
import {
  deleteMonitorCustomURI,
  getMonitorURISource,
  listMonitorCustomURIs,
  saveMonitorCustomURI,
  type MonitorCustomURIRule,
  type MonitorCustomURIInput,
} from '../../api/siteMonitor';
import { SPACING } from '../../styles/tokens';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { QuickRangeBar, SiteSelect, formatBytes } from './shared';

export default function URISource() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [siteId, setSiteId] = useState('');
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [subTab, setSubTab] = useState('global');
  const [editing, setEditing] = useState<MonitorCustomURIRule | null>();
  const [page, setPage] = useState(1);
  const [form] = Form.useForm<MonitorCustomURIInput>();

  const [uriPage, setURIPage] = useState(1);
  const [sourcePage, setSourcePage] = useState(1);
  const [sorting, setSorting] = useState<{ sort?: string; order?: string }>({});
  const filters = {
    siteId: siteId || undefined,
    range: date ? undefined : range,
    date: date || undefined,
  };
  const uriQuery = useQuery({
    queryKey: ['monitor-uri-source', 'uri', filters, uriPage, sorting],
    queryFn: ({ signal }) =>
      getMonitorURISource(
        {
          ...filters,
          ...sorting,
          page: uriPage,
          page_size: 12,
          section: 'uri',
        },
        signal,
      ),
    enabled: subTab === 'global',
  });
  const sourceQuery = useQuery({
    queryKey: ['monitor-uri-source', 'source', filters, sourcePage],
    queryFn: ({ signal }) =>
      getMonitorURISource(
        { ...filters, page: sourcePage, page_size: 12, section: 'source' },
        signal,
      ),
    enabled: subTab === 'global',
  });

  const customListQuery = useQuery({
    queryKey: ['monitor-custom-uris', siteId, range, date, page],
    queryFn: ({ signal }) =>
      listMonitorCustomURIs(
        {
          siteId: siteId || undefined,
          range: date ? undefined : range,
          date: date || undefined,
          page,
          page_size: 15,
        },
        signal,
      ),
    enabled: subTab === 'custom',
  });

  const saveMut = useMutation({
    mutationFn: (values: MonitorCustomURIInput) =>
      saveMonitorCustomURI(editing?.id, values),
    onSuccess: (_, values) => {
      void message.success(
        editing ? '已更新自定义 URI 规则' : '已添加自定义 URI 规则',
      );
      setEditing(undefined);
      form.resetFields();
      setSiteId(values.siteId || '');
      setPage(1);
      void queryClient.invalidateQueries({ queryKey: ['monitor-custom-uris'] });
    },
  });

  const deleteMut = useMutation({
    mutationFn: deleteMonitorCustomURI,
    onSuccess: async (_, id) => {
      await removeCachedRows<MonitorCustomURIRule>(
        queryClient,
        ['monitor-custom-uris'],
        (row) => row.id === id,
      );
      void message.success('已删除');
    },
  });

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={16} wrap>
            <SiteSelect
              value={siteId}
              onChange={(value) => {
                setSiteId(value);
                setPage(1);
                setURIPage(1);
                setSourcePage(1);
              }}
            />
            <QuickRangeBar
              range={range}
              onRangeChange={(value) => {
                setRange(value);
                setPage(1);
                setURIPage(1);
                setSourcePage(1);
              }}
              dateValue={date}
              onDateChange={(value) => {
                setDate(value);
                setPage(1);
                setURIPage(1);
                setSourcePage(1);
              }}
            />
          </Space>
          <Button
            icon={<RefreshCw size={14} />}
            loading={
              subTab === 'global'
                ? uriQuery.isFetching || sourceQuery.isFetching
                : customListQuery.isFetching
            }
            onClick={() =>
              void (subTab === 'global'
                ? Promise.all([uriQuery.refetch(), sourceQuery.refetch()])
                : customListQuery.refetch())
            }
          />
        </Flex>
      </Card>

      <Card size="small">
        <Tabs
          activeKey={subTab}
          onChange={setSubTab}
          tabBarExtraContent={
            subTab === 'custom' ? (
              <Button
                type="primary"
                size="small"
                icon={<Plus size={14} />}
                onClick={() => setEditing(null)}
              >
                添加自定义统计 URI
              </Button>
            ) : null
          }
          items={[
            {
              key: 'global',
              label: '全局统计',
              children: (
                <Row gutter={[SPACING.md, SPACING.md]}>
                  <Col xs={24} lg={12}>
                    <Card size="small" title="URI统计（TOP 100）">
                      <Table
                        size="small"
                        rowKey="uri"
                        dataSource={uriQuery.data?.uris ?? []}
                        loading={uriQuery.isLoading}
                        pagination={{
                          current: uriPage,
                          pageSize: 12,
                          total: uriQuery.data?.uriTotal,
                          simple: true,
                          showSizeChanger: false,
                          onChange: setURIPage,
                        }}
                        onChange={(_, __, sorter, extra) => {
                          if (extra.action !== 'sort' || Array.isArray(sorter))
                            return;
                          setSorting({
                            sort:
                              typeof sorter.field === 'string'
                                ? sorter.field
                                : undefined,
                            order: sorter.order ?? undefined,
                          });
                          setURIPage(1);
                        }}
                        locale={{
                          emptyText: <Empty description="暂无URI统计数据" />,
                        }}
                        columns={[
                          { title: 'URI', dataIndex: 'uri', ellipsis: true },
                          { title: '请求数', dataIndex: 'requests', width: 80 },
                          {
                            title: 'PV',
                            dataIndex: 'pv',
                            width: 72,
                            sorter: true,
                          },
                          {
                            title: 'UV',
                            dataIndex: 'uv',
                            width: 72,
                            sorter: true,
                          },
                          {
                            title: '流量',
                            dataIndex: 'traffic',
                            width: 96,
                            sorter: true,
                            render: (v: number) => formatBytes(v),
                          },
                        ]}
                      />
                    </Card>
                  </Col>
                  <Col xs={24} lg={12}>
                    <Card size="small" title="来源统计（TOP 100）">
                      <Table
                        size="small"
                        rowKey="source"
                        dataSource={sourceQuery.data?.sources ?? []}
                        loading={sourceQuery.isLoading}
                        pagination={{
                          current: sourcePage,
                          pageSize: 12,
                          total: sourceQuery.data?.sourceTotal,
                          simple: true,
                          showSizeChanger: false,
                          onChange: setSourcePage,
                        }}
                        locale={{
                          emptyText: <Empty description="暂无来源统计数据" />,
                        }}
                        columns={[
                          {
                            title: '来源',
                            dataIndex: 'source',
                            ellipsis: true,
                          },
                          {
                            title: '请求数',
                            dataIndex: 'requests',
                            width: 90,
                            align: 'right',
                          },
                        ]}
                      />
                    </Card>
                  </Col>
                </Row>
              ),
            },
            {
              key: 'custom',
              label: '自定义URI统计',
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  loading={customListQuery.isLoading}
                  pagination={{
                    current: page,
                    pageSize: 15,
                    total: customListQuery.data?.total ?? 0,
                    showSizeChanger: false,
                    onChange: setPage,
                  }}
                  dataSource={customListQuery.data?.list ?? []}
                  locale={{
                    emptyText: <Empty description="暂无自定义统计 URI" />,
                  }}
                  columns={[
                    {
                      title: '名称',
                      dataIndex: 'name',
                      width: 180,
                      render: (name, row) => name || row.uri,
                    },
                    { title: 'URI', dataIndex: 'uri' },
                    {
                      title: '匹配方式',
                      dataIndex: 'matchType',
                      width: 120,
                      render: (v: string) => (
                        <Tag>
                          {v === 'exact'
                            ? '精确匹配'
                            : v === 'contains'
                              ? '包含匹配'
                              : '前缀匹配'}
                        </Tag>
                      ),
                    },
                    {
                      title: '请求数',
                      dataIndex: ['stats', 'requests'],
                      width: 85,
                    },
                    { title: 'PV', dataIndex: ['stats', 'pv'], width: 72 },
                    { title: 'UV', dataIndex: ['stats', 'uv'], width: 72 },
                    {
                      title: '流量',
                      dataIndex: ['stats', 'traffic'],
                      width: 95,
                      render: formatBytes,
                    },
                    {
                      title: '操作',
                      width: 125,
                      render: (_, row) => (
                        <Space size={4}>
                          <Button
                            type="link"
                            size="small"
                            onClick={() => setEditing(row)}
                          >
                            编辑
                          </Button>
                          <Popconfirm
                            title="确认删除此规则？"
                            onConfirm={() => deleteMut.mutateAsync(row.id)}
                          >
                            <Button type="link" size="small" danger>
                              删除
                            </Button>
                          </Popconfirm>
                        </Space>
                      ),
                    },
                  ]}
                />
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={editing !== undefined}
        title={editing ? '编辑自定义统计 URI' : '添加自定义统计 URI'}
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        confirmLoading={saveMut.isPending}
        destroyOnHidden
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
          initialValues={editing ?? { siteId, matchType: 'prefix' }}
          preserve={false}
          onFinish={(vals) => saveMut.mutate(vals)}
        >
          <Form.Item label="站点" name="siteId">
            <SiteSelect showLabel={false} />
          </Form.Item>
          <Form.Item label="名称" name="name">
            <Input placeholder="可选，如 登录接口" />
          </Form.Item>
          <Form.Item
            label="URI"
            name="uri"
            rules={[{ required: true, message: '请输入 URI' }]}
          >
            <Input placeholder="/api/login" />
          </Form.Item>
          <Form.Item label="匹配方式" name="matchType">
            <Select
              options={[
                { value: 'prefix', label: '前缀匹配' },
                { value: 'exact', label: '精确匹配' },
                { value: 'contains', label: '包含匹配' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </Flex>
  );
}
