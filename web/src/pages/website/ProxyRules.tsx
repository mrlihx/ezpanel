import { t as translate } from '../../i18n';
import {
  Alert,
  App,
  Badge,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
} from 'antd';
import { useId, useState } from 'react';
import {
  DownOutlined,
  MinusCircleOutlined,
  PlusOutlined,
  RightOutlined,
} from '@ant-design/icons';
import type { ProxyRoute } from '../../api/website';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT, SPACING } from '../../styles/tokens';

type ProxyForm = Omit<ProxyRoute, 'rateLimit' | 'cacheTTL' | 'tlsVerify'> & {
  cacheTTL?: number | null;
  tlsPolicy?: 'verify' | 'off' | 'inherit';
  requestsPerSecond?: number | null;
  burst?: number | null;
};

export default function ProxyRules({
  routes,
  onSave,
  pending,
  disabled,
  error,
}: {
  routes: ProxyRoute[];
  onSave: (routes: ProxyRoute[]) => Promise<boolean>;
  pending: boolean;
  disabled: boolean;
  error: string;
}) {
  const { modal } = App.useApp();
  const [form] = Form.useForm<ProxyForm>();
  const [editing, setEditing] = useState<number>();
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const advancedId = useId();
  const requestsPerSecond = Form.useWatch('requestsPerSecond', form);
  const target = Form.useWatch('target', form);
  const tlsPolicy = Form.useWatch('tlsPolicy', form);
  const isHTTPS = target?.trim().startsWith('https://');
  const inheritsTLS =
    editing !== undefined &&
    routes[editing]?.target === target?.trim() &&
    routes[editing]?.tlsVerify === undefined;
  function open(index: number) {
    const route = routes[index];
    form.resetFields();
    form.setFieldsValue({
      ...(route ?? {
        name: '',
        path: routes.length ? '' : '/',
        target: '',
        host: '$host',
        enabled: true,
      }),
      webSocket: route?.webSocket ?? true,
      tlsPolicy:
        route?.target.startsWith('https://') && route.tlsVerify === undefined
          ? 'inherit'
          : route?.tlsVerify === false
            ? 'off'
            : 'verify',
      cacheTTL: route?.cacheTTL ?? 0,
      requestsPerSecond: route?.rateLimit?.requestsPerSecond ?? 0,
      burst: route?.rateLimit?.burst ?? 0,
    });
    setAdvancedOpen(false);
    setEditing(index);
  }
  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Button
        type="primary"
        icon={<PlusOutlined />}
        disabled={disabled || pending || routes.length >= 50}
        onClick={() => open(routes.length)}
      >
        {translate('ui.add_reverse_proxy')}
      </Button>
      <ContentSizedTable<ProxyRoute>
        fillColumn="target"
        rowKey="path"
        dataSource={routes}
        pagination={false}
        locale={{ emptyText: translate('ui.there_is_no_reverse_agent_rule') }}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name', width: 156 },
          { title: translate('ui.proxy_path'), dataIndex: 'path', width: 150 },
          { title: translate('ui.target_url'), dataIndex: 'target' },
          {
            title: translate('ui.status_3'),
            key: 'status',
            render: (_, route) => (
              <Badge
                status={route.enabled ? 'success' : 'default'}
                text={
                  route.enabled
                    ? translate('ui.enabled_2')
                    : translate('ui.disabled_2')
                }
              />
            ),
          },
          {
            title: translate('ui.actions_2'),
            render: (_, route, index) => (
              <Space size={12}>
                <Button
                  type="link"
                  disabled={disabled || pending}
                  onClick={() => open(index)}
                >
                  {translate('ui.edit_2')}
                </Button>
                <Button
                  type="link"
                  danger
                  disabled={disabled || pending}
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.delete_reverse_proxy', route.name),
                      okButtonProps: { danger: true },
                      onOk: async () => {
                        await onSave(
                          routes.filter((item) => item.path !== route.path),
                        );
                      },
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={editing !== undefined}
        forceRender
        centered
        width={LAYOUT.databaseModalWidth}
        title={
          editing === routes.length
            ? translate('ui.add_reverse_proxy')
            : translate('ui.modify_reverse_proxy')
        }
        confirmLoading={pending}
        maskClosable={false}
        styles={{ body: { maxHeight: '70dvh', overflowY: 'auto' } }}
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        okText={translate('ui.save_2')}
        cancelText={translate('ui.cancel_2')}
      >
        {error && editing !== undefined && (
          <Alert
            showIcon
            type="error"
            message={error}
            style={{ marginBottom: SPACING.lg }}
          />
        )}
        <Form
          form={form}
          className="proxy-rule-form"
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
          colon={false}
          onValuesChange={(values: Partial<ProxyForm>) => {
            if (
              values.target !== undefined &&
              editing !== undefined &&
              form.getFieldValue('tlsPolicy') === 'inherit' &&
              routes[editing]?.target !== values.target.trim()
            ) {
              form.setFieldValue('tlsPolicy', 'verify');
            }
          }}
          onFinishFailed={({ errorFields }) => {
            if (errorFields.some(({ name }) => name[0] === 'headers'))
              setAdvancedOpen(true);
          }}
          onFinish={async ({
            cacheTTL,
            requestsPerSecond,
            burst,
            tlsPolicy,
            tlsCaPem,
            ...values
          }) => {
            if (editing === undefined) return;
            const next = [...routes];
            next[editing] = {
              ...values,
              webSocket: values.webSocket ?? true,
              tlsVerify:
                values.target.trim().startsWith('https://') &&
                tlsPolicy !== 'inherit'
                  ? tlsPolicy !== 'off'
                  : undefined,
              tlsCaPem:
                values.target.trim().startsWith('https://') &&
                tlsPolicy === 'verify'
                  ? tlsCaPem?.trim() || undefined
                  : undefined,
              cacheTTL: cacheTTL || undefined,
              rateLimit: requestsPerSecond
                ? { requestsPerSecond, burst: burst ?? 0 }
                : undefined,
            };
            if (await onSave(next)) setEditing(undefined);
          }}
        >
          <Form.Item
            name="enabled"
            label={translate('ui.open_agent')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            name="name"
            label={translate('ui.proxy_name')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input maxLength={150} />
          </Form.Item>
          <Form.Item
            name="path"
            label={translate('ui.proxy_path')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input placeholder="/api/" maxLength={255} />
          </Form.Item>
          <Form.Item
            name="target"
            label={translate('ui.target_url')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input placeholder="http://127.0.0.1:8080/" />
          </Form.Item>
          <Form.Item name="host" label={translate('ui.send_domain_name')}>
            <Input
              placeholder={translate(
                'ui.leave_empty_to_use_the_target_host_fill',
              )}
            />
          </Form.Item>
          {isHTTPS && (
            <>
              <Form.Item
                name="tlsPolicy"
                label={translate('ui.upstream_certificates')}
                extra={
                  tlsPolicy === 'off'
                    ? translate(
                        'ui.after_closing_it_is_not_possible_to_confirm',
                      )
                    : undefined
                }
              >
                <Select
                  options={[
                    {
                      value: 'verify',
                      label: translate('ui.authentication_certificate'),
                    },
                    ...(inheritsTLS
                      ? [
                          {
                            value: 'inherit',
                            label: translate(
                              'ui.follow_openresty_original_settings',
                            ),
                          },
                        ]
                      : []),
                    {
                      value: 'off',
                      label: translate('ui.skip_authentication'),
                    },
                  ]}
                />
              </Form.Item>
              {tlsPolicy === 'verify' && (
                <Form.Item
                  name="tlsCaPem"
                  label={translate('ui.private_ca')}
                  extra={translate(
                    'ui.leave_empty_the_system_ca_using_openresty_packaging',
                  )}
                >
                  <Input.TextArea
                    rows={3}
                    placeholder="-----BEGIN CERTIFICATE-----"
                  />
                </Form.Item>
              )}
            </>
          )}
          <Form.Item
            label={
              <Button
                type="link"
                icon={advancedOpen ? <DownOutlined /> : <RightOutlined />}
                aria-expanded={advancedOpen}
                aria-controls={advancedId}
                onClick={() => setAdvancedOpen(!advancedOpen)}
                style={{ paddingInline: 0 }}
              >
                {translate('ui.advanced_configuration')}
              </Button>
            }
            style={{ marginBottom: 0 }}
          />
          <div id={advancedId} hidden={!advancedOpen}>
            <Form.Item
              name="webSocket"
              label="WebSocket"
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Form.Item
              name="cacheTTL"
              label={translate('ui.cache_length')}
              extra={translate('ui.fill_in_0_to_close_requests_with_cookie')}
            >
              <InputNumber
                min={0}
                max={86400}
                precision={0}
                suffix={translate('ui.sec_3')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              name="requestsPerSecond"
              label={translate('ui.request_speed_limit')}
              extra={translate('ui.filling_0_off_by_client_ip_over_limit')}
            >
              <InputNumber
                min={0}
                max={10000}
                precision={0}
                suffix={translate('ui.seconds')}
              />
            </Form.Item>
            <Form.Item name="burst" label={translate('ui.allow_breakup')}>
              <InputNumber
                min={0}
                max={10000}
                precision={0}
                suffix={translate('ui.numbers_2')}
                disabled={!requestsPerSecond}
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.custom_header')}
              extra={translate('ui.fills_in_a_fixed_value_and_leaves_blank')}
            >
              <Form.List name="headers">
                {(fields, { add, remove }) => (
                  <>
                    {fields.map(({ key, name }) => (
                      <div key={key} className="proxy-header-fields">
                        <Form.Item name={[name, 'direction']} noStyle>
                          <Select
                            aria-label={translate('ui.header_direction')}
                            popupMatchSelectWidth={false}
                            options={[
                              {
                                value: 'request',
                                label: translate('ui.request'),
                              },
                              {
                                value: 'response',
                                label: translate('ui.response'),
                              },
                            ]}
                          />
                        </Form.Item>
                        <Form.Item
                          name={[name, 'name']}
                          rules={[
                            {
                              required: true,
                              pattern: /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/,
                              message: translate('ui.header_name_invalid'),
                            },
                          ]}
                        >
                          <Input
                            aria-label={translate('ui.header_name')}
                            placeholder={translate('ui.name')}
                            maxLength={64}
                          />
                        </Form.Item>
                        <Form.Item name={[name, 'value']} noStyle>
                          <Input
                            aria-label={translate('ui.header_value')}
                            placeholder={translate('ui.value_2')}
                            maxLength={2048}
                          />
                        </Form.Item>
                        <Button
                          type="text"
                          icon={<MinusCircleOutlined />}
                          aria-label={translate('ui.remove_header')}
                          onClick={() => remove(name)}
                        />
                      </div>
                    ))}
                    <Button
                      icon={<PlusOutlined />}
                      disabled={fields.length >= 20}
                      onClick={() =>
                        add({
                          direction: 'request',
                          name: '',
                          value: '',
                        })
                      }
                    >
                      {translate('ui.add_header')}
                    </Button>
                  </>
                )}
              </Form.List>
            </Form.Item>
          </div>
        </Form>
      </Modal>
    </Space>
  );
}
