import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import {
  Alert,
  Button,
  Form,
  Input,
  Card,
  Select,
  Skeleton,
  Space,
  Tag,
} from 'antd';
import IPSettings from './IPSettings';
import { testDNS, type DNSResult } from '../../api/toolbox';
import ContentSizedTable from '../../components/ContentSizedTable';
import type { ToolboxPageState } from './index';

export default function ToolIpPanel({
  busy,
  confirm,
  dns,
  dnsForm,
  dnsRows,
  formProps,
  ip,
  modal,
  save,
  setBusy,
  setDNSRows,
}: Pick<
  ToolboxPageState,
  | 'busy'
  | 'confirm'
  | 'dns'
  | 'dnsForm'
  | 'dnsRows'
  | 'formProps'
  | 'ip'
  | 'modal'
  | 'save'
  | 'setBusy'
  | 'setDNSRows'
>) {
  return (
    <div className="tools-ip-settings">
      {ip.data && (
        <Card title={translate('ui.ip_settings')}>
          <IPSettings data={ip.data} onChanged={ip.refetch} />
        </Card>
      )}
      {
        <Card title={translate('ui.dns_settings')}>
          {dns.error && (
            <Alert
              type="error"
              message={dns.error.message}
              action={
                <Button onClick={() => void dns.refetch()}>
                  {translate('ui.retry')}
                </Button>
              }
            />
          )}
          {dns.isPending && <Skeleton active />}
          {dns.data && (
            <Space direction="vertical" size={16} style={{ width: '100%' }}>
              <Form
                {...formProps}
                form={dnsForm}
                initialValues={{
                  primary: dns.data.servers[0] ?? '',
                  secondary: dns.data.servers[1] ?? '',
                }}
                onFinish={(v) =>
                  confirm(
                    t('ui.save_dns_settings'),
                    t(
                      'ui.incorrect_settings_can_disrupt_dns_resolution_on_this',
                    ),
                    () =>
                      save('dns', {
                        servers: [v.primary, v.secondary].filter(Boolean),
                      }),
                  )
                }
              >
                <Form.Item
                  label={translate('ui.main_dns')}
                  name="primary"
                  rules={[{ required: true }]}
                >
                  <Input style={{ width: '100%', maxWidth: 360 }} />
                </Form.Item>
                <Form.Item
                  label={translate('ui.stand_by_dns')}
                  name="secondary"
                >
                  <Input style={{ width: '100%', maxWidth: 360 }} />
                </Form.Item>
                <Form.Item label={translate('ui.quick_selection')}>
                  <Select
                    style={{ width: '100%', maxWidth: 360 }}
                    placeholder={translate('ui.please_select_public_dns')}
                    options={dns.data.providers.map((p) => ({
                      value: p.id,
                      label: p.name,
                    }))}
                    onChange={(id) => {
                      const p = dns.data!.providers.find((p) => p.id === id)!;
                      dnsForm.setFieldsValue({
                        primary: p.primary,
                        secondary: p.secondary,
                      });
                    }}
                  />
                </Form.Item>
                <Form.Item label=" " style={{ marginBottom: 0 }}>
                  <Space wrap>
                    <Button
                      loading={busy}
                      onClick={async () => {
                        setBusy(true);
                        try {
                          setDNSRows((await testDNS({ recommend: true })).list);
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      {translate('ui.speeding_and_recommending')}
                    </Button>
                    <Button
                      loading={busy}
                      onClick={async () => {
                        const v = await dnsForm.validateFields();
                        setBusy(true);
                        try {
                          setDNSRows(
                            (
                              await testDNS({
                                servers: [v.primary, v.secondary].filter(
                                  Boolean,
                                ),
                              })
                            ).list,
                          );
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      {translate('ui.test')}
                    </Button>
                    <Button htmlType="submit" type="primary" loading={busy}>
                      {translate('ui.save_2')}
                    </Button>
                  </Space>
                </Form.Item>
              </Form>
              {dnsRows && (
                <ContentSizedTable<DNSResult>
                  fillColumn="name"
                  size="small"
                  rowKey="id"
                  dataSource={dnsRows}
                  pagination={false}
                  columns={[
                    { title: 'DNS', dataIndex: 'name' },
                    { title: translate('ui.main_dns'), dataIndex: 'primary' },
                    {
                      title: translate('ui.stand_by_dns'),
                      render: (_, r) => r.secondary || '—',
                    },
                    {
                      title: translate('ui.tcp_delay'),
                      render: (_, r) =>
                        r.latency === null ? '—' : `${r.latency.toFixed(1)} ms`,
                    },
                    {
                      title: translate('ui.dns_lookup_time'),
                      render: (_, r) =>
                        r.resolveMs === null
                          ? '—'
                          : `${r.resolveMs.toFixed(1)} ms`,
                    },
                    {
                      title: translate('ui.availability'),
                      render: (_, r) => (
                        <Tag
                          color={r.success === r.total ? 'success' : 'warning'}
                        >
                          {r.success}/{r.total}
                        </Tag>
                      ),
                    },
                    {
                      title: translate('ui.actions_2'),
                      render: (_, r) => (
                        <Space>
                          <Button
                            type="link"
                            onClick={() =>
                              dnsForm.setFieldsValue({
                                primary: r.primary,
                                secondary: r.secondary,
                              })
                            }
                          >
                            {translate('ui.select_2')}
                          </Button>
                          <Button
                            type="link"
                            onClick={() =>
                              modal.info({
                                title: r.name,
                                content: r.errors.length
                                  ? r.errors.map((e) => <div key={e}>{e}</div>)
                                  : translate(
                                      'ui.this_time_this_is_all_working',
                                    ),
                              })
                            }
                          >
                            {translate('ui.details_2')}
                          </Button>
                        </Space>
                      ),
                    },
                  ]}
                />
              )}
              <Alert
                showIcon
                type="info"
                message={translate(
                  'ui.the_server_ranks_resolvers_by_success_rate_and',
                )}
              />
            </Space>
          )}
        </Card>
      }
    </div>
  );
}
