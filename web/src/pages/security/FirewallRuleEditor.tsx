import { t as translate } from '../../i18n';
import { firewallRuleNames } from './firewallLabels';
import {
  DatePicker,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Switch,
} from 'antd';
import { LAYOUT } from '../../styles/tokens';
import { saveFirewallRule } from '../../api/security';
import { type Dayjs } from 'dayjs';
import { countryOptions } from './countries';

import type { FirewallPageState } from './Firewall';

export default function FirewallRuleEditor({
  editing,
  form,
  kind,
  message,
  peerMode,
  portMode,
  query,
  setEditing,
  setWorking,
  working,
}: Pick<
  FirewallPageState,
  | 'editing'
  | 'form'
  | 'kind'
  | 'message'
  | 'peerMode'
  | 'portMode'
  | 'query'
  | 'setEditing'
  | 'setWorking'
  | 'working'
>) {
  return (
    <Modal
      open={!!editing}
      title={`${editing === 'new' ? translate('ui.add_2') : translate('ui.edit_2')}${firewallRuleNames[kind]}`}
      width={LAYOUT.shellWidth}
      maskClosable={false}
      confirmLoading={working}
      onCancel={() => setEditing(undefined)}
      onOk={async () => {
        const values = await form.validateFields();
        setWorking(true);
        try {
          await saveFirewallRule(
            {
              kind,
              protocol: kind === 'region' ? 'both' : values.protocol || 'both',
              ports:
                kind === 'region' && values.portMode === 'all'
                  ? 'all'
                  : values.ports || '',
              peer:
                kind === 'region' ||
                (kind !== 'ip' && values.peerMode === 'all')
                  ? 'any'
                  : values.peer,
              direction: kind === 'region' ? 'both' : values.direction || 'in',
              country:
                kind === 'region'
                  ? (values.countries as string[]).join(',')
                  : '',
              targetIP: values.targetIP || '',
              targetPort: values.targetPort || 0,
              policy: kind === 'forward' ? 'allow' : values.policy,
              enabled: values.enabled,
              remark: values.remark || '',
              expiresAt: values.expiresAt
                ? (values.expiresAt as Dayjs).toISOString()
                : null,
            },
            editing && editing !== 'new' ? editing.id : undefined,
          );
          setEditing(undefined);
          await query.refetch();
          message.success(translate('ui.rules_saved'));
        } finally {
          setWorking(false);
        }
      }}
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
      >
        {(kind === 'port' || kind === 'forward') && (
          <>
            <Form.Item
              name="protocol"
              label={translate('ui.agreements')}
              rules={[{ required: true }]}
            >
              <Select
                options={[
                  { label: 'TCP', value: 'tcp' },
                  { label: 'UDP', value: 'udp' },
                  { label: 'TCP/UDP', value: 'both' },
                ]}
              />
            </Form.Item>
            <Form.Item
              name="ports"
              label={
                kind === 'forward'
                  ? translate('ui.source_port')
                  : translate('ui.port')
              }
              rules={[{ required: true }]}
            >
              <Input
                placeholder={
                  kind === 'forward'
                    ? translate('ui.like_8080')
                    : translate('ui.for_example_80_80_443_8000_8100')
                }
              />
            </Form.Item>
          </>
        )}
        {kind === 'forward' && (
          <>
            <Form.Item name="targetIP" label={translate('ui.target_ip')}>
              <Input
                placeholder={translate(
                  'ui.leave_a_blank_and_forward_it_to_this',
                )}
              />
            </Form.Item>
            <Form.Item
              name="targetPort"
              label={translate('ui.destination_port')}
              rules={[{ required: true }]}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
          </>
        )}
        {kind === 'region' ? (
          <>
            <Form.Item
              name="countries"
              label={translate('ui.country_area')}
              rules={[
                {
                  required: true,
                  message: translate('ui.please_select_a_country_or_area'),
                },
              ]}
            >
              <Select
                mode="multiple"
                showSearch
                optionFilterProp="label"
                options={countryOptions}
                placeholder={translate(
                  'ui.several_countries_or_areas_are_selected',
                )}
                maxTagCount="responsive"
              />
            </Form.Item>
            <Form.Item name="portMode" label={translate('ui.port')}>
              <Select
                options={[
                  { value: 'all', label: translate('ui.all_ports') },
                  { value: 'specified', label: translate('ui.specify_port') },
                ]}
              />
            </Form.Item>
            {portMode === 'specified' && (
              <Form.Item
                name="ports"
                label={translate('ui.specify_port')}
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_port'),
                  },
                ]}
              >
                <Input
                  placeholder={translate(
                    'ui.for_example_80_443_8000_8100_matching_tcp',
                  )}
                />
              </Form.Item>
            )}
          </>
        ) : (
          <>
            {kind !== 'ip' && (
              <Form.Item name="peerMode" label={translate('ui.source')}>
                <Select
                  options={[
                    { value: 'all', label: translate('ui.all_ips') },
                    { value: 'specified', label: translate('ui.assign_ip') },
                  ]}
                />
              </Form.Item>
            )}
            {(kind === 'ip' || peerMode === 'specified') && (
              <Form.Item
                name="peer"
                label={
                  kind === 'ip'
                    ? translate('ui.ip_address_web')
                    : translate('ui.assign_ip')
                }
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_an_ip_or_web_section'),
                  },
                ]}
                extra={translate('ui.one_ip_or_cidr_section_per_line_which')}
              >
                <Input.TextArea
                  rows={5}
                  placeholder={'192.168.1.10\n192.168.2.0/24\n2001:db8::1'}
                />
              </Form.Item>
            )}
          </>
        )}
        {kind !== 'forward' && (
          <>
            <Form.Item
              name="policy"
              label={translate('ui.policy')}
              rules={[{ required: true }]}
            >
              <Select
                options={[
                  { label: translate('ui.let_go'), value: 'allow' },
                  { label: translate('ui.reject'), value: 'deny' },
                ]}
              />
            </Form.Item>
            {kind !== 'region' && (
              <Form.Item
                name="direction"
                label={translate('ui.direction')}
                rules={[{ required: true }]}
              >
                <Select
                  options={[
                    { label: translate('ui.inbound'), value: 'in' },
                    { label: translate('ui.outbound'), value: 'out' },
                  ]}
                />
              </Form.Item>
            )}
          </>
        )}
        <Form.Item
          name="enabled"
          label={translate('ui.enable_rules')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item name="remark" label={translate('ui.notes')}>
          <Input maxLength={150} />
        </Form.Item>
        {kind === 'ip' && (
          <Form.Item name="expiresAt" label={translate('ui.expiry_time')}>
            <DatePicker
              showTime
              placeholder={translate('ui.leave_blank_for_no_expiration')}
              style={{ width: '100%' }}
            />
          </Form.Item>
        )}
      </Form>
    </Modal>
  );
}
