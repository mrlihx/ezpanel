import { t as translate } from '../../i18n';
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
import { language } from '../../i18n';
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
      message.success(
        vars.id
          ? translate('ui.custom_rules_updated')
          : translate('ui.custom_rule_created'),
      );
      setModalOpen(false);
      setEditing(null);
      void queryClient.invalidateQueries({ queryKey: ['waf-rules'] });
    },
  });

  const deleteCustomMutation = useMutation({
    mutationFn: deleteWAFCustomRule,
    onSuccess: async (_, id) => {
      message.success(translate('ui.custom_rule_deleted'));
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
      message.success(translate('ui.exempted_from_misreported_exemption'));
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
        title={translate('ui.custom_rules')}
        extra={
          <Space>
            <Button
              icon={<Terminal size={14} />}
              onClick={() => setSimOpen(true)}
            >
              {translate('ui.ruler_simulator')}
            </Button>
            <Button type="primary" onClick={openCreate}>
              {translate('ui.add_custom_rule')}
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
            emptyText: translate('ui.no_custom_rule_at_this_time_click_new'),
          }}
          columns={[
            {
              title: translate('ui.priority'),
              dataIndex: 'priority',
              width: 80,
            },
            { title: translate('ui.rule_name'), dataIndex: 'name', width: 160 },
            {
              title: translate('ui.sites'),
              width: 180,
              render: (_, row) => {
                const ids =
                  row.siteIds && row.siteIds.length > 0
                    ? row.siteIds
                    : row.siteId
                      ? row.siteId.split(',').filter(Boolean)
                      : [];
                if (ids.length === 0)
                  return <Tag>{translate('ui.applies_to_all_sites')}</Tag>;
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
              title: translate('ui.match_conditions'),
              render: (_, row) => (
                <Space size={4} wrap>
                  <Tag>{row.matchField}</Tag>
                  <Tag color="blue">{row.matchOperator}</Tag>
                  <Typography.Text code>{row.matchValue}</Typography.Text>
                </Space>
              ),
            },
            {
              title: translate('ui.actions'),
              dataIndex: 'action',
              width: 90,
              render: (v: string) =>
                v === 'allow' ? (
                  <Tag color="green">{translate('ui.let_go')}</Tag>
                ) : v === 'observe' ? (
                  <Tag color="orange">{translate('ui.monitor')}</Tag>
                ) : (
                  <Tag color="red">{translate('ui.blocked_2')}</Tag>
                ),
            },
            {
              title: translate('ui.number_of_hits'),
              dataIndex: 'hitCount',
              width: 100,
              render: (v: number | undefined) => (
                <Tag color={(v ?? 0) > 0 ? 'volcano' : 'default'}>{v ?? 0}</Tag>
              ),
            },
            {
              title: translate('ui.status_3'),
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
              title: translate('ui.actions_2'),
              width: 130,
              render: (_, row) => (
                <Space size="small">
                  <Button
                    type="link"
                    size="small"
                    onClick={() => openEdit(row)}
                  >
                    {translate('ui.edit_3')}
                  </Button>
                  <Popconfirm
                    title={translate('ui.delete_the_custom_rule')}
                    onConfirm={() => deleteCustomMutation.mutate(row.id)}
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
      </Card>

      {(exemptionsQuery.data?.list ?? []).length > 0 && (
        <Card
          title={translate(
            'ui.misreporting_list_of_exemptions_historical_exemptions_added',
          )}
        >
          <Table
            rowKey="id"
            scroll={{ x: 'max-content' }}
            loading={exemptionsQuery.isLoading}
            dataSource={exemptionsQuery.data?.list ?? []}
            pagination={false}
            columns={[
              {
                title: translate('ui.rule_id'),
                dataIndex: 'ruleId',
                width: 150,
              },
              {
                title: translate('ui.release_uri'),
                dataIndex: 'uri',
                render: (v: string) => (
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {v}
                  </Typography.Text>
                ),
              },
              { title: translate('ui.notes'), dataIndex: 'remark' },
              {
                title: translate('ui.created'),
                dataIndex: 'createdAt',
                width: 170,
                render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
              },
              {
                title: translate('ui.actions_2'),
                width: 90,
                render: (_, row) => (
                  <Popconfirm
                    title={translate('ui.remove_the_immunity_rule')}
                    onConfirm={() => deleteExemptionMutation.mutate(row.id)}
                  >
                    <Button type="link" size="small" danger>
                      {translate('ui.delete_3')}
                    </Button>
                  </Popconfirm>
                ),
              },
            ]}
          />
        </Card>
      )}

      <Modal
        title={
          editing
            ? translate('ui.edit_custom_rules')
            : translate('ui.add_custom_rule')
        }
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
          labelCol={{ flex: language === 'en' ? '132px' : '96px' }}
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
            label={translate('ui.rule_name')}
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_rule_name'),
              },
            ]}
          >
            <Input
              placeholder={translate(
                'ui.for_example_block_specific_reptiles_ua',
              )}
            />
          </Form.Item>
          <Form.Item name="siteIds" label={translate('ui.sites')}>
            <Select
              mode="multiple"
              allowClear
              placeholder={translate(
                'ui.leave_empty_means_global_validity_multiple_selections',
              )}
              options={siteOptions}
            />
          </Form.Item>
          <Form.Item
            name="priority"
            label={translate('ui.priority')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={9999} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            name="action"
            label={translate('ui.action')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { label: translate('ui.interception_403'), value: 'block' },
                { label: translate('ui.observe_only'), value: 'observe' },
                { label: translate('ui.direct_release'), value: 'allow' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="matchField"
            label={translate('ui.field')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { label: translate('ui.uri_path'), value: 'uri' },
                { label: translate('ui.query_arguments'), value: 'query' },
                { label: translate('ui.uri_arguments'), value: 'args' },
                { label: 'User-Agent', value: 'user_agent' },
                { label: translate('ui.http_method'), value: 'method' },
                { label: translate('ui.client_ip'), value: 'ip' },
                {
                  label: translate('ui.specify_the_header_of_the_request'),
                  value: 'header',
                },
              ]}
            />
          </Form.Item>
          {matchField === 'header' && (
            <Form.Item
              name="headerName"
              label={translate('ui.request_header_name')}
              rules={[
                {
                  required: true,
                  message: translate(
                    'ui.please_enter_the_name_of_the_requested_header',
                  ),
                },
              ]}
            >
              <Input placeholder={translate('ui.for_example_x_custom_token')} />
            </Form.Item>
          )}
          <Form.Item
            name="matchOperator"
            label={translate('ui.match_type')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                {
                  label: translate('ui.include_no_case_sensitive'),
                  value: 'contains',
                },
                { label: translate('ui.prefix_match'), value: 'prefix' },
                { label: translate('ui.exact_match'), value: 'exact' },
                { label: translate('ui.regular_match_pcre'), value: 'regex' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="matchValue"
            label={translate('ui.match_value')}
            rules={[
              { required: true, message: translate('ui.please_enter_a_match') },
            ]}
          >
            <Input.TextArea
              rows={3}
              placeholder={translate(
                'ui.enter_keyword_precise_value_or_regular_expression',
              )}
              style={{ fontFamily: MONO_FONT }}
            />
          </Form.Item>
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input placeholder={translate('ui.optional_remarks_information')} />
          </Form.Item>
          <Form.Item
            name="enabled"
            label={translate('ui.enabled')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </Form>
      </Modal>
      <WafSimulatorModal open={simOpen} onClose={() => setSimOpen(false)} />
    </Flex>
  );
}
