import { t as translate } from '../../i18n';
import { Alert, Button, Input, Select, Form, Switch } from 'antd';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { saveRedirect } from '../../api/website';

import type { SiteSettingsState } from './SiteSettingsContent';

export default function SiteRedirectPanel({
  apply,
  id,
  manageable,
  pending,
  site,
}: Pick<SiteSettingsState, 'apply' | 'id' | 'manageable' | 'pending'> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  return (
    <Form
      key={site.updatedAt}
      layout="horizontal"
      colon={false}
      labelCol={{ flex: LAYOUT.formLabelWidth }}
      wrapperCol={{ flex: 1 }}
      initialValues={{
        enabled: site.redirectEnabled,
        target: site.redirectTarget,
        code: site.redirectCode,
        keepUri: site.redirectKeepUri,
      }}
      onFinish={(values) => void apply(() => saveRedirect(id, values))}
    >
      <Alert
        type="info"
        showIcon
        message={translate('ui.is_valid_for_all_domain_names_in_this')}
        style={{ marginBottom: SPACING.lg }}
      />
      <Form.Item
        name="enabled"
        label={translate('ui.enable_redirection')}
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item name="code" label={translate('ui.redirect_type')}>
        <Select
          options={[
            { value: 301, label: translate('ui.301_redirect_permanently') },
            { value: 302, label: translate('ui.302_temporary_reorientation') },
          ]}
        />
      </Form.Item>
      <Form.Item
        name="target"
        label={translate('ui.destination_address')}
        rules={[
          ({ getFieldValue }) => ({
            validator: (_, value) =>
              !getFieldValue('enabled') || value?.trim()
                ? Promise.resolve()
                : Promise.reject(
                    new Error(translate('ui.enter_the_destination_address')),
                  ),
          }),
        ]}
      >
        <Input placeholder="https://example.com" />
      </Form.Item>
      <Form.Item
        name="keepUri"
        label={translate('ui.retain_request_path')}
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item label=" ">
        <Button
          type="primary"
          htmlType="submit"
          loading={pending}
          disabled={!manageable}
        >
          {translate('ui.save_2')}
        </Button>
      </Form.Item>
    </Form>
  );
}
