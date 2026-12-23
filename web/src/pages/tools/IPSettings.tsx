import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
} from 'antd';
import {
  finishIPSettings,
  tryIPSettings,
  type IPSettingsData,
} from '../../api/toolbox';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

type IPForm = {
  enabled: boolean;
  dhcp: boolean;
  addresses: string;
  gateway: string;
  acceptRA: 'default' | 'yes' | 'no';
};

const backendLabels: Record<NonNullable<IPSettingsData['backend']>, string> = {
  netplan: 'Netplan',
  networkmanager: 'NetworkManager',
  'systemd-networkd': 'systemd-networkd',
  ifupdown: 'ifupdown (/etc/network/interfaces)',
  readonly: 'Read-only',
};

export default function IPSettings({
  data,
  onChanged,
}: {
  data: IPSettingsData;
  onChanged: () => Promise<unknown>;
}) {
  const { message } = App.useApp();
  const [selected, setSelected] = useState<string>();
  const [family, setFamily] = useState<4 | 6>(4);
  const start = useMutation({
    mutationFn: tryIPSettings,
    onSettled: onChanged,
  });
  const finish = useMutation({
    mutationFn: finishIPSettings,
    onSuccess: (_, action) =>
      void message.success(
        action === 'confirm'
          ? translate('ui.ip_settings_saved')
          : translate('ui.restored_original_ip_settings'),
      ),
    onSettled: onChanged,
  });
  const devices = data.list ?? [];
  const device = devices.find((item) => item.id === selected) ?? devices[0];
  if (!device) {
    return (
      <Alert
        showIcon
        type="info"
        message={translate('ui.no_network_interface_found')}
      />
    );
  }
  const editable = (data.editable ?? data.supported) && !device.readOnly;
  const values = family === 4 ? device.ipv4 : device.ipv6;
  const busy = start.isPending || finish.isPending;
  const formDisabled = !editable || busy || !!data.trial;
  const backendLabel = data.backend
    ? (backendLabels[data.backend] ?? data.backend)
    : '';
  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      {!editable && (
        <Alert
          showIcon
          type="info"
          message={translate('ui.ip_backend_readonly_notice')}
        />
      )}
      <Form<IPForm>
        key={`${device.id}:${family}:${JSON.stringify(values)}`}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
        colon={false}
        initialValues={{
          ...values,
          enabled: values.enabled ?? true,
          addresses: values.addresses.join('\n'),
          acceptRA:
            values.enabled === false || values.acceptRA === null
              ? 'default'
              : values.acceptRA
                ? 'yes'
                : 'no',
        }}
        onFinish={(form) => {
          const disableIPv6 = family === 6 && !form.enabled;
          start.mutate({
            interface: device.id,
            family,
            enabled: family === 6 ? form.enabled : undefined,
            dhcp: !disableIPv6 && form.dhcp,
            addresses: disableIPv6
              ? []
              : (form.addresses ?? '')
                  .split(/\r?\n/)
                  .map((address) => address.trim())
                  .filter(Boolean),
            gateway: disableIPv6 ? '' : form.gateway,
            acceptRA: disableIPv6
              ? false
              : family === 4 || form.acceptRA === 'default'
                ? null
                : form.acceptRA === 'yes',
          });
        }}
      >
        <Form.Item label={translate('ui.network_interface')}>
          <Space wrap align="center">
            <Select
              aria-label={translate('ui.network_interface')}
              style={{ minWidth: 160 }}
              value={device.id}
              onChange={setSelected}
              options={devices.map((item) => ({
                value: item.id,
                label: item.name,
              }))}
            />
            <Segmented<4 | 6>
              aria-label={translate('ui.ip_protocol')}
              value={family}
              onChange={setFamily}
              options={[
                { label: 'IPv4', value: 4 },
                { label: 'IPv6', value: 6 },
              ]}
            />
            {backendLabel && (
              <Tag color={editable ? 'blue' : 'default'} style={{ margin: 0 }}>
                {translate('ui.ip_network_backend')}: {backendLabel}
              </Tag>
            )}
          </Space>
        </Form.Item>
        <Form.Item label={translate('ui.current_address')}>
          <Space wrap size={[6, 6]}>
            {device.current.length
              ? device.current.map((address) => (
                  <Tag key={address} style={{ margin: 0 }}>
                    {address}
                  </Tag>
                ))
              : translate('ui.not_yet')}
          </Space>
        </Form.Item>
        {family === 6 && (
          <Form.Item
            name="enabled"
            label={translate('ui.enable_ipv6')}
            valuePropName="checked"
          >
            <Switch disabled={formDisabled} />
          </Form.Item>
        )}
        <Form.Item
          noStyle
          shouldUpdate={(previous, next) => previous.enabled !== next.enabled}
        >
          {({ getFieldValue }) =>
            family === 6 && !getFieldValue('enabled') ? (
              <Form.Item label=" ">
                <Alert
                  type="info"
                  message={translate(
                    'ui.the_ipv6_address_and_default_gateway_of_the',
                  )}
                />
              </Form.Item>
            ) : (
              <>
                <Form.Item
                  name="dhcp"
                  label={family === 4 ? 'DHCP' : 'DHCPv6'}
                  valuePropName="checked"
                >
                  <Switch disabled={formDisabled} />
                </Form.Item>
                {family === 6 && (
                  <Form.Item
                    name="acceptRA"
                    label={translate('ui.ipv6_route_announcement')}
                  >
                    <Select
                      disabled={formDisabled}
                      style={{ width: '100%', maxWidth: 320 }}
                      options={[
                        {
                          label: translate('ui.system_default'),
                          value: 'default',
                        },
                        { label: translate('ui.received'), value: 'yes' },
                        { label: translate('ui.close_2'), value: 'no' },
                      ]}
                    />
                  </Form.Item>
                )}
                <Form.Item
                  name="addresses"
                  label={translate('ui.static_address')}
                  extra={translate('ui.fill_in_the_ip_and_prefix_length_one')}
                >
                  <Input.TextArea
                    disabled={formDisabled}
                    rows={3}
                    style={{ width: '100%', maxWidth: 360 }}
                    placeholder={
                      family === 4 ? '192.0.2.10/24' : '2001:db8::10/64'
                    }
                  />
                </Form.Item>
                <Form.Item
                  name="gateway"
                  label={translate('ui.static_gateway')}
                >
                  <Input
                    disabled={formDisabled}
                    style={{ width: '100%', maxWidth: 360 }}
                    placeholder={translate('ui.can_leave_a_space')}
                  />
                </Form.Item>
              </>
            )
          }
        </Form.Item>
        {editable && (
          <Form.Item label=" " style={{ marginBottom: 0 }}>
            <Button
              type="primary"
              htmlType="submit"
              disabled={formDisabled}
              loading={start.isPending}
            >
              {translate('ui.trial_settings')}
            </Button>
          </Form.Item>
        )}
      </Form>
      {data.trial && (
        <Alert
          showIcon
          type="warning"
          message={translate(
            'ui.ip_settings_are_being_tested_please_in_prior',
            formatTime(data.trial.deadline),
          )}
          description={translate(
            'ui.reverts_the_previous_settings_automatically_after_the_time',
          )}
          action={
            <Space wrap>
              <Button loading={busy} onClick={() => finish.mutate('cancel')}>
                {translate('ui.restore_previous_settings')}
              </Button>
              <Button
                type="primary"
                loading={busy}
                onClick={() => finish.mutate('confirm')}
              >
                {translate('ui.confirm_and_save')}
              </Button>
            </Space>
          }
        />
      )}
    </Space>
  );
}
