import { t as translate } from '../../i18n';
import { monitorLabel } from '../../i18n/monitor';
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
        editing
          ? translate('ui.updated_custom_uri_rules')
          : translate('ui.added_custom_uri_rules'),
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
      void message.success(translate('ui.deleted'));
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
                {translate('ui.add_custom_statistics_uri')}
              </Button>
            ) : null
          }
          items={[
            {
              key: 'global',
              label: translate('ui.global_statistics'),
              children: (
                <Row gutter={[SPACING.md, SPACING.md]}>
                  <Col xs={24} lg={12}>
                    <Card
                      size="small"
                      title={translate('ui.uri_statistics_top_100')}
                    >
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
                          emptyText: (
                            <Empty
                              description={translate(
                                'ui.no_statistics_available_for_uri',
                              )}
                            />
                          ),
                        }}
                        columns={[
                          { title: 'URI', dataIndex: 'uri', ellipsis: true },
                          {
                            title: translate('ui.number_requested'),
                            dataIndex: 'requests',
                            width: 80,
                          },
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
                            title: translate('ui.traffic'),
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
                    <Card
                      size="small"
                      title={translate('ui.source_statistics_top_100')}
                    >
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
                          emptyText: (
                            <Empty
                              description={translate(
                                'ui.source_statistics_not_available_for_the_time_being',
                              )}
                            />
                          ),
                        }}
                        columns={[
                          {
                            title: translate('ui.source'),
                            dataIndex: 'source',
                            render: monitorLabel,
                            ellipsis: true,
                          },
                          {
                            title: translate('ui.number_requested'),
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
              label: translate('ui.customise_url_statistics'),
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
                    emptyText: (
                      <Empty
                        description={translate(
                          'ui.no_custom_statistics_available_uri',
                        )}
                      />
                    ),
                  }}
                  columns={[
                    {
                      title: translate('ui.name'),
                      dataIndex: 'name',
                      width: 180,
                      render: (name, row) => name || row.uri,
                    },
                    { title: 'URI', dataIndex: 'uri' },
                    {
                      title: translate('ui.match_type'),
                      dataIndex: 'matchType',
                      width: 120,
                      render: (v: string) => (
                        <Tag>
                          {v === 'exact'
                            ? translate('ui.exact_match')
                            : v === 'contains'
                              ? translate('ui.include_matches')
                              : translate('ui.prefix_match')}
                        </Tag>
                      ),
                    },
                    {
                      title: translate('ui.number_requested'),
                      dataIndex: ['stats', 'requests'],
                      width: 85,
                    },
                    { title: 'PV', dataIndex: ['stats', 'pv'], width: 72 },
                    { title: 'UV', dataIndex: ['stats', 'uv'], width: 72 },
                    {
                      title: translate('ui.traffic'),
                      dataIndex: ['stats', 'traffic'],
                      width: 95,
                      render: formatBytes,
                    },
                    {
                      title: translate('ui.actions_2'),
                      width: 125,
                      render: (_, row) => (
                        <Space size={4}>
                          <Button
                            type="link"
                            size="small"
                            onClick={() => setEditing(row)}
                          >
                            {translate('ui.edit_3')}
                          </Button>
                          <Popconfirm
                            title={translate(
                              'ui.confirmed_deletion_of_this_rule',
                            )}
                            onConfirm={() => deleteMut.mutateAsync(row.id)}
                          >
                            <Button type="link" size="small" danger>
                              {translate('ui.delete_3')}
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
        title={
          editing
            ? translate('ui.edit_custom_statistics_uri')
            : translate('ui.add_custom_statistics_uri')
        }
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
          <Form.Item label={translate('ui.site')} name="siteId">
            <SiteSelect showLabel={false} />
          </Form.Item>
          <Form.Item label={translate('ui.name')} name="name">
            <Input placeholder={translate('ui.optional_e_g_login_interface')} />
          </Form.Item>
          <Form.Item
            label="URI"
            name="uri"
            rules={[
              { required: true, message: translate('ui.please_enter_uri') },
            ]}
          >
            <Input placeholder="/api/login" />
          </Form.Item>
          <Form.Item label={translate('ui.match_type')} name="matchType">
            <Select
              options={[
                { value: 'prefix', label: translate('ui.prefix_match') },
                { value: 'exact', label: translate('ui.exact_match') },
                { value: 'contains', label: translate('ui.include_matches') },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </Flex>
  );
}
