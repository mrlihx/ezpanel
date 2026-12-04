import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import { Terminal } from 'lucide-react';
import {
  createWAFCustomRule,
  deleteWAFCustomRule,
  deleteWAFExemption,
  listWAFExemptions,
  listWAFRules,
  listWAFSiteOptions,
  updateWAFCustomRule,
  type WAFCustomRule,
} from '../../api/waf';
import WafSimulatorModal from './WafSimulatorModal';
import { MONO_FONT, SPACING } from '../../styles/tokens';

export default function Rules() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [modalOpen, setModalOpen] = useState(false);
  const [simOpen, setSimOpen] = useState(false);
  const [editing, setEditing] = useState<WAFCustomRule | null>(null);
  const [form] = Form.useForm();
  const matchField = Form.useWatch('matchField', form);

  const rulesQuery = useQuery({
    queryKey: ['waf-rules'],
    queryFn: listWAFRules,
  });

  const sitesQuery = useQuery({
    queryKey: ['waf-site-options'],
    queryFn: listWAFSiteOptions,
  });

  const exemptionsQuery = useQuery({
    queryKey: ['waf-exemptions'],
    queryFn: listWAFExemptions,
  });

  const saveCustomMutation = useMutation({
    mutationFn: ({
      id,
      values,
    }: {
      id?: string;
      values: Omit<WAFCustomRule, 'id'>;
    }) => (id ? updateWAFCustomRule(id, values) : createWAFCustomRule(values)),
    onSuccess: (_, vars) => {
      message.success(vars.id ? '自定义规则已更新' : '自定义规则已创建');
      setModalOpen(false);
      setEditing(null);
      void queryClient.invalidateQueries({ queryKey: ['waf-rules'] });
    },
  });

  const deleteCustomMutation = useMutation({
    mutationFn: deleteWAFCustomRule,
    onSuccess: async (_, id) => {
      message.success('自定义规则已删除');
      await queryClient.cancelQueries({ queryKey: ['waf-rules'] });
      queryClient.setQueryData<Awaited<ReturnType<typeof listWAFRules>>>(
        ['waf-rules'],
        (data) =>
          data && {
            ...data,
            custom: data.custom.filter((row) => row.id !== id),
          },
      );
    },
  });

  const deleteExemptionMutation = useMutation({
    mutationFn: deleteWAFExemption,
    onSuccess: async (_, id) => {
      await removeCachedRows(
        queryClient,
        ['waf-exemptions'],
        (row) => row.id === id,
      );
      message.success('已移除误报豁免');
    },
  });

  const siteOptions = (sitesQuery.data?.list ?? []).map((s) => ({
    label: s.name,
    value: s.siteId,
  }));

  const siteNameMap = new Map(
    (sitesQuery.data?.list ?? []).map((s) => [s.siteId, s.name]),
  );

  const openCreate = () => {
    setEditing(null);
    form.resetFields();
    form.setFieldsValue({
      name: '',
      siteIds: [],
      enabled: true,
      priority: 100,
      action: 'block',
      matchField: 'uri',
      matchOperator: 'contains',
      matchValue: '',
      headerName: '',
      remark: '',
    });
    setModalOpen(true);
  };

  const openEdit = (row: WAFCustomRule) => {
    setEditing(row);
    form.resetFields();
    form.setFieldsValue({
      ...row,
      siteIds:
        row.siteIds && row.siteIds.length > 0
          ? row.siteIds
          : row.siteId
            ? row.siteId.split(',').filter(Boolean)
            : [],
    });
    setModalOpen(true);
  };

  return (
    <Flex vertical gap={SPACING.lg}>
      <Card
        title="自定义规则"
        extra={
          <Space>
            <Button
              icon={<Terminal size={14} />}
              onClick={() => setSimOpen(true)}
            >
              规则模拟器
            </Button>
            <Button type="primary" onClick={openCreate}>
              新增自定义规则
            </Button>
          </Space>
        }
      >
        <Table
          rowKey="id"
          scroll={{ x: 'max-content' }}
          loading={rulesQuery.isLoading}
          dataSource={rulesQuery.data?.custom ?? []}
          pagination={false}
          locale={{
            emptyText: '暂无自定义规则，点击右上角「新增自定义规则」添加',
          }}
          columns={[
            { title: '优先级', dataIndex: 'priority', width: 80 },
            { title: '规则名称', dataIndex: 'name', width: 160 },
            {
              title: '生效站点',
              width: 180,
              render: (_, row) => {
                const ids =
                  row.siteIds && row.siteIds.length > 0
                    ? row.siteIds
                    : row.siteId
                      ? row.siteId.split(',').filter(Boolean)
                      : [];
                if (ids.length === 0) return <Tag>全局生效</Tag>;
                return (
                  <Space size={4} wrap>
                    {ids.map((sid) => (
                      <Tag key={sid}>{siteNameMap.get(sid) ?? sid}</Tag>
                    ))}
                  </Space>
                );
              },
            },
            {
              title: '匹配条件',
              render: (_, row) => (
                <Space size={4} wrap>
                  <Tag>{row.matchField}</Tag>
                  <Tag color="blue">{row.matchOperator}</Tag>
                  <Typography.Text code>{row.matchValue}</Typography.Text>
                </Space>
              ),
            },
            {
              title: '动作',
              dataIndex: 'action',
              width: 90,
              render: (v: string) =>
                v === 'allow' ? (
                  <Tag color="green">放行</Tag>
                ) : v === 'observe' ? (
                  <Tag color="orange">观察</Tag>
                ) : (
                  <Tag color="red">拦截</Tag>
                ),
            },
            {
              title: '命中次数',
              dataIndex: 'hitCount',
              width: 100,
              render: (v: number | undefined) => (
                <Tag color={(v ?? 0) > 0 ? 'volcano' : 'default'}>{v ?? 0}</Tag>
              ),
            },
            {
              title: '状态',
              dataIndex: 'enabled',
              width: 86,
              render: (v: boolean, row) => (
                <Switch
                  size="small"
                  checked={v}
                  loading={saveCustomMutation.isPending}
                  onChange={(checked) =>
                    saveCustomMutation.mutate({
                      id: row.id,
                      values: {
                        name: row.name,
                        siteId: row.siteId,
                        siteIds: row.siteIds ?? [],
                        enabled: checked,
                        priority: row.priority,
                        action: row.action,
                        matchField: row.matchField,
                        matchOperator: row.matchOperator,
                        matchValue: row.matchValue,
                        headerName: row.headerName,
                        remark: row.remark,
                      },
                    })
                  }
                />
              ),
            },
            {
              title: '操作',
              width: 130,
              render: (_, row) => (
                <Space size="small">
                  <Button
                    type="link"
                    size="small"
                    onClick={() => openEdit(row)}
                  >
                    编辑
                  </Button>
                  <Popconfirm
                    title="删除该自定义规则？"
                    onConfirm={() => deleteCustomMutation.mutate(row.id)}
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
      </Card>

      {(exemptionsQuery.data?.list ?? []).length > 0 && (
        <Card title="误报豁免列表（已添加的历史豁免）">
          <Table
            rowKey="id"
            scroll={{ x: 'max-content' }}
            loading={exemptionsQuery.isLoading}
            dataSource={exemptionsQuery.data?.list ?? []}
            pagination={false}
            columns={[
              { title: '规则 ID', dataIndex: 'ruleId', width: 150 },
              {
                title: '放行 URI',
                dataIndex: 'uri',
                render: (v: string) => (
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {v}
                  </Typography.Text>
                ),
              },
              { title: '备注', dataIndex: 'remark' },
              {
                title: '创建时间',
                dataIndex: 'createdAt',
                width: 170,
                render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
              },
              {
                title: '操作',
                width: 90,
                render: (_, row) => (
                  <Popconfirm
                    title="移除该豁免规则？"
                    onConfirm={() => deleteExemptionMutation.mutate(row.id)}
                  >
                    <Button type="link" size="small" danger>
                      删除
                    </Button>
                  </Popconfirm>
                ),
              },
            ]}
          />
        </Card>
      )}

      <Modal
        title={editing ? '编辑自定义规则' : '新增自定义规则'}
        open={modalOpen}
        onCancel={() => {
          setModalOpen(false);
          setEditing(null);
        }}
        onOk={() => void form.submit()}
        confirmLoading={saveCustomMutation.isPending}
        width={600}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: '96px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          onFinish={(values) =>
            saveCustomMutation.mutate({
              id: editing?.id,
              values: {
                name: values.name,
                siteId: (values.siteIds ?? []).join(','),
                siteIds: values.siteIds ?? [],
                enabled: !!values.enabled,
                priority: values.priority,
                action: values.action,
                matchField: values.matchField,
                matchOperator: values.matchOperator,
                matchValue: values.matchValue,
                headerName: values.headerName || '',
                remark: values.remark || '',
              },
            })
          }
        >
          <Form.Item
            name="name"
            label="规则名称"
            rules={[{ required: true, message: '请输入规则名称' }]}
          >
            <Input placeholder="例如：屏蔽特定爬虫 UA" />
          </Form.Item>
          <Form.Item name="siteIds" label="生效站点">
            <Select
              mode="multiple"
              allowClear
              placeholder="留空表示全局生效，可多选"
              options={siteOptions}
            />
          </Form.Item>
          <Form.Item
            name="priority"
            label="优先级"
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={9999} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            name="action"
            label="处置动作"
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { label: '拦截 (403)', value: 'block' },
                { label: '仅观察', value: 'observe' },
                { label: '直接放行', value: 'allow' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="matchField"
            label="匹配字段"
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { label: 'URI 路径', value: 'uri' },
                { label: 'Query 参数', value: 'query' },
                { label: 'URI + 参数', value: 'args' },
                { label: 'User-Agent', value: 'user_agent' },
                { label: 'HTTP 方法', value: 'method' },
                { label: '客户端 IP', value: 'ip' },
                { label: '指定请求头', value: 'header' },
              ]}
            />
          </Form.Item>
          {matchField === 'header' && (
            <Form.Item
              name="headerName"
              label="请求头名称"
              rules={[{ required: true, message: '请输入请求头名称' }]}
            >
              <Input placeholder="例如：X-Custom-Token" />
            </Form.Item>
          )}
          <Form.Item
            name="matchOperator"
            label="匹配方式"
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { label: '包含 (不区分大小写)', value: 'contains' },
                { label: '前缀匹配', value: 'prefix' },
                { label: '精确匹配', value: 'exact' },
                { label: '正则匹配 (PCRE)', value: 'regex' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="matchValue"
            label="匹配内容"
            rules={[{ required: true, message: '请输入匹配内容' }]}
          >
            <Input.TextArea
              rows={3}
              placeholder="输入关键字、精确值或正则表达式"
              style={{ fontFamily: MONO_FONT }}
            />
          </Form.Item>
          <Form.Item name="remark" label="备注">
            <Input placeholder="可选备注信息" />
          </Form.Item>
          <Form.Item name="enabled" label="启用状态" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>
      <WafSimulatorModal open={simOpen} onClose={() => setSimOpen(false)} />
    </Flex>
  );
}
