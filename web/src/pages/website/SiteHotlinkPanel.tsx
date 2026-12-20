import { bi, t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Form,
  Input,
  Space,
  Spin,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { saveSiteHotlink, siteExtras } from '../../api/website';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { SPACING } from '../../styles/tokens';

type Props = {
  id: string;
  domains: string[];
  manageable: boolean;
  onSaved: () => void;
};

type FormValues = {
  suffixes: string;
  domainsText: string;
  returnValue: string;
  enabled: boolean;
  allowEmpty: boolean;
};

const DEFAULT_SUFFIXES = 'jpg,jpeg,gif,png,js,css';

export default function SiteHotlinkPanel({
  id,
  domains,
  manageable,
  onSaved,
}: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const query = useQuery({
    queryKey: ['website-extras', id],
    queryFn: () => siteExtras(id),
  });

  const domainsKey = domains.join('\n');

  useEffect(() => {
    if (!query.data) return;
    const savedDomains = query.data.hotlinkDomains ?? [];
    const defaultDomains =
      savedDomains.length > 0
        ? savedDomains
        : domainsKey
            .split('\n')
            .map((d) => d.split(':')[0]?.trim())
            .filter((d): d is string => Boolean(d));
    form.setFieldsValue({
      suffixes: query.data.hotlinkSuffixes || DEFAULT_SUFFIXES,
      domainsText: [...new Set(defaultDomains)].join('\n'),
      returnValue: query.data.hotlinkReturn || '404',
      enabled: Boolean(query.data.hotlinkEnabled),
      allowEmpty: Boolean(query.data.hotlinkAllowEmpty),
    });
  }, [form, query.data, domainsKey]);

  const onFinish = async (values: FormValues) => {
    setSaving(true);
    setError('');
    try {
      const domainList = (values.domainsText ?? '')
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      await saveSiteHotlink(id, {
        enabled: Boolean(values.enabled),
        suffixes: values.suffixes?.trim() ?? '',
        domains: domainList,
        return: values.returnValue?.trim() || '404',
        allowEmpty: Boolean(values.allowEmpty),
      });
      void message.success(
        bi('防盗链设置已保存并生效', 'Hotlink protection saved and applied'),
      );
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
    <ApplicationSettingsForm
      form={form}
      disabled={!manageable}
      onFinish={(values) => void onFinish(values as FormValues)}
    >
      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      <Form.Item
        name="suffixes"
        label={bi('URL 后缀', 'File Extensions')}
        rules={[
          {
            required: true,
            whitespace: true,
            message: bi('请填写 URL 后缀', 'Please enter file extensions'),
          },
        ]}
      >
        <Input placeholder={DEFAULT_SUFFIXES} style={{ maxWidth: 420 }} />
      </Form.Item>
      <Form.Item name="domainsText" label={bi('许可域名', 'Allowed Domains')}>
        <Input.TextArea
          rows={5}
          placeholder={bi(
            '每行一个域名，如 example.com 或 *.example.com',
            'One domain per line, e.g. example.com or *.example.com',
          )}
          style={{ maxWidth: 420 }}
        />
      </Form.Item>
      <Form.Item
        name="returnValue"
        label={bi('响应资源', 'Rejection Response')}
        rules={[
          {
            required: true,
            whitespace: true,
            message: bi('请填写响应资源', 'Please enter rejection response'),
          },
        ]}
      >
        <Input placeholder="404" style={{ maxWidth: 420 }} />
      </Form.Item>
      <Form.Item label=" " colon={false}>
        <Space size={24} wrap>
          <Form.Item name="enabled" valuePropName="checked" noStyle>
            <Checkbox>{bi('启用防盗链', 'Enable Hotlink Protection')}</Checkbox>
          </Form.Item>
          <Form.Item name="allowEmpty" valuePropName="checked" noStyle>
            <Checkbox>
              {bi('允许空 HTTP_REFERER 请求', 'Allow Empty HTTP_REFERER')}
            </Checkbox>
          </Form.Item>
        </Space>
      </Form.Item>
      <Form.Item label=" " colon={false}>
        <Button type="primary" htmlType="submit" loading={saving}>
          {translate('ui.save_2')}
        </Button>
      </Form.Item>
      <Form.Item label=" " colon={false} style={{ marginBottom: 0 }}>
        <Typography.Text
          type="secondary"
          style={{ fontSize: 12, lineHeight: 1.8, display: 'block' }}
        >
          {bi(
            '•【URL 后缀】一般填写文件后缀，每个文件后缀使用 "," 分隔，如：png,jpg',
            '• [File Extensions] Comma-separated file extensions, e.g. png,jpg,js,css',
          )}
          <br />
          {bi(
            '•【许可域名】允许作为来路的域名，每行一个域名，如：www.example.com（支持 *.example.com）',
            '• [Allowed Domains] Domains allowed in Referer header, one per line (supports *.example.com)',
          )}
          <br />
          {bi(
            '•【响应资源】可设置 404/403 等状态码，也可以设置一个有效资源，如：/security.png',
            '• [Rejection Response] HTTP status code like 404/403 or a fallback resource path like /security.png',
          )}
          <br />
          {bi(
            '•【允许空 HTTP_REFERER 请求】是否允许浏览器直接访问，若网站访问异常可尝试开启此功能',
            '• [Allow Empty HTTP_REFERER] Allow direct browser visits with no Referer header',
          )}
        </Typography.Text>
      </Form.Item>
    </ApplicationSettingsForm>
  );
}
