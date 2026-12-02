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
      setError('请至少填写一个新域名');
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
      void message.success('站点已克隆');
      onCloned();
    } catch (e) {
      setError(e instanceof Error ? e.message : '克隆失败');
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
          label="新站点名称"
          name="name"
          rules={[{ required: true, message: '请填写新站点名称' }]}
        >
          <Input placeholder="例如：my-site-staging" />
        </Form.Item>
        <Form.Item
          label="新域名"
          name="domainsText"
          rules={[{ required: true, message: '请填写至少一个新域名' }]}
          extra="每行一个域名（可带端口，如 example.com:8080）"
        >
          <Input.TextArea
            rows={3}
            placeholder={'staging.example.com\nwww.staging.example.com'}
          />
        </Form.Item>
        <Form.Item label="网站根目录" name="root">
          <Input placeholder="留空则按新站点名称自动生成" />
        </Form.Item>
        <Form.Item label=" ">
          <Button
            type="primary"
            htmlType="submit"
            loading={pending}
            disabled={!manageable}
          >
            立即克隆
          </Button>
        </Form.Item>
      </Form>
    </>
  );
}
