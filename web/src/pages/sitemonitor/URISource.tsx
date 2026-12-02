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
  createMonitorCustomURI,
  deleteMonitorCustomURI,
  getMonitorURISource,
  listMonitorCustomURIs,
} from '../../api/siteMonitor';
import { SPACING } from '../../styles/tokens';
import { QuickRangeBar, SiteSelect, formatBytes } from './shared';

export default function URISource() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [siteId, setSiteId] = useState('');
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [subTab, setSubTab] = useState('global');
  const [addOpen, setAddOpen] = useState(false);
  const [form] = Form.useForm();

  const statsQuery = useQuery({
    queryKey: ['monitor-uri-source', siteId, range, date],
    queryFn: () =>
      getMonitorURISource({
        siteId: siteId || undefined,
        range: date ? undefined : range,
        date: date || undefined,
      }),
    enabled: subTab === 'global',
    placeholderData: (prev) => prev,
  });

  const customListQuery = useQuery({
    queryKey: ['monitor-custom-uris'],
    queryFn: listMonitorCustomURIs,
    enabled: subTab === 'custom',
  });

  const createMut = useMutation({
    mutationFn: createMonitorCustomURI,
    onSuccess: () => {
      setAddOpen(false);
      form.resetFields();
      void queryClient.invalidateQueries({ queryKey: ['monitor-custom-uris'] });
      void message.success('已添加自定义 URI 规则');
    },
  });

  const deleteMut = useMutation({
    mutationFn: deleteMonitorCustomURI,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['monitor-custom-uris'] });
      void message.success('已删除');
    },
  });

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={16} wrap>
            <SiteSelect value={siteId} onChange={setSiteId} />
            {subTab === 'global' && (
              <QuickRangeBar
                range={range}
                onRangeChange={setRange}
                dateValue={date}
                onDateChange={setDate}
              />
            )}
          </Space>
          <Button
            icon={<RefreshCw size={14} />}
            loading={
              subTab === 'global'
                ? statsQuery.isFetching
                : customListQuery.isFetching
            }
            onClick={() =>
              void (subTab === 'global'
                ? statsQuery.refetch()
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
                onClick={() => setAddOpen(true)}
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
                        dataSource={statsQuery.data?.uris ?? []}
                        pagination={{ pageSize: 12, simple: true }}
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
                            sorter: (a, b) => a.pv - b.pv,
                          },
                          {
                            title: 'UV',
                            dataIndex: 'uv',
                            width: 72,
                            sorter: (a, b) => a.uv - b.uv,
                          },
                          {
                            title: '流量',
                            dataIndex: 'traffic',
                            width: 96,
                            sorter: (a, b) => a.traffic - b.traffic,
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
                        dataSource={statsQuery.data?.sources ?? []}
                        pagination={{ pageSize: 12, simple: true }}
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
                  pagination={{ pageSize: 15 }}
                  dataSource={customListQuery.data ?? []}
                  locale={{
                    emptyText: <Empty description="暂无自定义统计 URI" />,
                  }}
                  columns={[
                    { title: '名称', dataIndex: 'name', width: 180 },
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
                      title: '操作',
                      width: 90,
                      render: (_, row) => (
                        <Popconfirm
                          title="确认删除？"
                          onConfirm={() => deleteMut.mutate(row.id)}
                        >
                          <Button type="link" size="small" danger>
                            删除
                          </Button>
                        </Popconfirm>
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
        open={addOpen}
        title="添加自定义统计 URI"
        onCancel={() => setAddOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={createMut.isPending}
        destroyOnClose
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
          initialValues={{ matchType: 'prefix' }}
          onFinish={(vals) =>
            createMut.mutate({ ...vals, siteId: siteId || '' })
          }
        >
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
