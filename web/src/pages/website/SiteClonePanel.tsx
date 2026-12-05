import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, App, Button, Form, Input } from 'antd';
import { cloneWebsite } from '../../api/website';
import { LAYOUT, SPACING } from '../../styles/tokens';
import type { SiteSettingsState } from './SiteSettingsContent';

type FormValues = {
  name: string;
  domainsText: string;
  root: string;
};

export default function SiteClonePanel({
  manageable,
  onCloned,
  site,
}: Pick<SiteSettingsState, 'manageable'> & {
  onCloned: () => void;
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');

  const submit = async (values: FormValues) => {
    const domains = values.domainsText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (!domains.length) {
      setError(translate('ui.please_fill_in_at_least_one_new_domain_2'));
      return;
    }
    setPending(true);
    setError('');
    try {
      await cloneWebsite(site.id, {
        name: values.name.trim(),
        domains,
        root: values.root?.trim() ?? '',
      });
      void message.success(translate('ui.site_cloned'));
      onCloned();
    } catch (e) {
      setError(e instanceof Error ? e.message : translate('ui.cloning_failed'));
    } finally {
      setPending(false);
    }
  };

  return (
    <>
      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      <Form
        key={site.id}
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={{
          name: `${site.name}-copy`,
          domainsText: '',
          root: site.root ? `${site.root}-copy` : '',
        }}
        onFinish={submit}
      >
        <Form.Item
          label={translate('ui.new_site_name')}
          name="name"
          rules={[
            {
              required: true,
              message: translate('ui.please_fill_in_the_name_of_the_new'),
            },
          ]}
        >
          <Input placeholder={translate('ui.for_example_m_site_stagging')} />
        </Form.Item>
        <Form.Item
          label={translate('ui.new_domain_name')}
          name="domainsText"
          rules={[
            {
              required: true,
              message: translate('ui.please_fill_in_at_least_one_new_domain'),
            },
          ]}
          extra={translate('ui.one_domain_name_per_row_with_port_e')}
        >
          <Input.TextArea
            rows={3}
            placeholder={'staging.example.com\nwww.staging.example.com'}
          />
        </Form.Item>
        <Form.Item label={translate('ui.web_roots_directory')} name="root">
          <Input
            placeholder={translate(
              'ui.leave_empty_automatically_by_the_name_of_the',
            )}
          />
        </Form.Item>
        <Form.Item label=" ">
          <Button
            type="primary"
            htmlType="submit"
            loading={pending}
            disabled={!manageable}
          >
            {translate('ui.cloning_now')}
          </Button>
        </Form.Item>
      </Form>
    </>
  );
}
