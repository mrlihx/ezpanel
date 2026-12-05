import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Divider,
  Form,
  Input,
  InputNumber,
  Spin,
  Switch,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { saveSiteExtras, siteExtras } from '../../api/website';
import { SPACING } from '../../styles/tokens';

type Props = {
  id: string;
  manageable: boolean;
  onSaved: () => void;
};

type FormValues = {
  maintenanceEnabled: boolean;
  maintenanceAllowIPsText: string;
  maintenanceHtml: string;
  basicAuthEnabled: boolean;
  basicAuthUser: string;
  basicAuthPassword: string;
  gzipEnabled: boolean;
  staticCacheDays: number;
};

export default function SiteExtrasPanel({ id, manageable, onSaved }: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const query = useQuery({
    queryKey: ['website-extras', id],
    queryFn: () => siteExtras(id),
  });

  const maintenanceEnabled = Form.useWatch('maintenanceEnabled', form);
  const basicAuthEnabled = Form.useWatch('basicAuthEnabled', form);

  useEffect(() => {
    if (!query.data) return;
    form.setFieldsValue({
      maintenanceEnabled: query.data.maintenanceEnabled,
      maintenanceAllowIPsText: (query.data.maintenanceAllowIPs ?? []).join(
        '\n',
      ),
      maintenanceHtml: query.data.maintenanceHtml ?? '',
      basicAuthEnabled: query.data.basicAuthEnabled,
      basicAuthUser: query.data.basicAuthUser ?? '',
      basicAuthPassword: '',
      gzipEnabled: query.data.gzipEnabled,
      staticCacheDays: query.data.staticCacheDays ?? 0,
    });
  }, [form, query.data]);

  const onFinish = async (values: FormValues) => {
    setSaving(true);
    setError('');
    try {
      const allowIPs = (values.maintenanceAllowIPsText ?? '')
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      await saveSiteExtras(id, {
        maintenanceEnabled: !!values.maintenanceEnabled,
        maintenanceAllowIPs: allowIPs,
        maintenanceHtml: values.maintenanceHtml ?? '',
        basicAuthEnabled: !!values.basicAuthEnabled,
        basicAuthUser: values.basicAuthUser?.trim() ?? '',
        basicAuthPassword: values.basicAuthPassword || undefined,
        gzipEnabled: !!values.gzipEnabled,
        staticCacheDays: Number(values.staticCacheDays || 0),
      });
      void message.success(
        translate(
          'ui.maintenance_and_performance_settings_saved_and_effective',
        ),
      );
      form.setFieldValue('basicAuthPassword', '');
      void query.refetch();
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : translate('ui.save_failed'));
    } finally {
      setSaving(false);
    }
  };

  if (query.isPending) return <Spin />;
  if (query.isError && !query.data) {
    return (
      <Alert
        type="error"
        showIcon
        message={
          query.error instanceof Error
            ? query.error.message
            : translate('ui.loading_failed')
        }
        action={
          <Button onClick={() => void query.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  }

  return (
    <Form
      form={form}
      layout="horizontal"
      labelCol={{ span: 6 }}
      wrapperCol={{ span: 18 }}
      onFinish={onFinish}
      disabled={!manageable}
    >
      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginBottom: SPACING.md }}
        />
      )}

      <Divider orientation="left" plain style={{ marginTop: 0 }}>
        {translate('ui.maintenance_mode')}
      </Divider>
      <Form.Item
        label={translate('ui.open_maintenance_mode')}
        name="maintenanceEnabled"
        valuePropName="checked"
        extra={translate('ui.the_non_white_list_ip_access_will_return')}
      >
        <Switch />
      </Form.Item>
      {maintenanceEnabled && (
        <>
          <Form.Item
            label={translate('ui.release_white_list_ip')}
            name="maintenanceAllowIPsText"
            extra={translate('ui.one_ip_per_line_normal_preview_site_in')}
          >
            <Input.TextArea rows={2} placeholder={'127.0.0.1\n192.168.1.10'} />
          </Form.Item>
          <Form.Item
            label={translate('ui.custom_maintenance_html')}
            name="maintenanceHtml"
            extra={translate('ui.leave_empty_and_use_the_system_default_to')}
          >
            <Input.TextArea rows={3} placeholder="<html>...</html>" />
          </Form.Item>
        </>
      )}

      <Divider orientation="left" plain>
        {translate('ui.access_authentication_basicauth')}
      </Divider>
      <Form.Item
        label={translate('ui.open_basicauth')}
        name="basicAuthEnabled"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      {basicAuthEnabled && (
        <>
          <Form.Item
            label={translate('ui.authenticate_username')}
            name="basicAuthUser"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_username'),
              },
            ]}
          >
            <Input placeholder="admin" />
          </Form.Item>
          <Form.Item
            label={translate('ui.authentication_password')}
            name="basicAuthPassword"
            rules={[
              {
                required: !query.data?.hasBasicAuthPassword,
                message: translate('ui.please_set_access_password'),
              },
            ]}
            extra={
              query.data?.hasBasicAuthPassword
                ? translate('ui.the_password_has_been_set_and_the_blank')
                : translate('ui.new_password_up_to_72_bytes')
            }
          >
            <Input.Password
              placeholder={translate('ui.enter_a_new_password')}
            />
          </Form.Item>
        </>
      )}

      <Divider orientation="left" plain>
        {translate('ui.performance_optimization')}
      </Divider>
      <Form.Item
        label={translate('ui.enable_gzip_compression')}
        name="gzipEnabled"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item
        label={translate('ui.static_resource_cache_days')}
        name="staticCacheDays"
        extra={translate('ui.set_the_browser_cache_days_for_css_js')}
      >
        <InputNumber min={0} max={3650} style={{ width: 160 }} />
      </Form.Item>

      <Form.Item wrapperCol={{ offset: 6, span: 18 }}>
        <Button type="primary" htmlType="submit" loading={saving}>
          {translate('ui.save_reload')}
        </Button>
      </Form.Item>
    </Form>
  );
}
