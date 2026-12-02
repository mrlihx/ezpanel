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
      void message.success('维护与性能设置已保存并生效');
      form.setFieldValue('basicAuthPassword', '');
      void query.refetch();
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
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
          query.error instanceof Error ? query.error.message : '加载失败'
        }
        action={<Button onClick={() => void query.refetch()}>重试</Button>}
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
        维护模式
      </Divider>
      <Form.Item
        label="开启维护模式"
        name="maintenanceEnabled"
        valuePropName="checked"
        extra="开启后非白名单 IP 访问将返回 503 维护页"
      >
        <Switch />
      </Form.Item>
      {maintenanceEnabled && (
        <>
          <Form.Item
            label="放行白名单 IP"
            name="maintenanceAllowIPsText"
            extra="每行一个 IP，白名单内可正常预览站点"
          >
            <Input.TextArea rows={2} placeholder={'127.0.0.1\n192.168.1.10'} />
          </Form.Item>
          <Form.Item
            label="自定义维护 HTML"
            name="maintenanceHtml"
            extra="留空则使用系统默认维护提示页"
          >
            <Input.TextArea rows={3} placeholder="<html>...</html>" />
          </Form.Item>
        </>
      )}

      <Divider orientation="left" plain>
        访问认证 (BasicAuth)
      </Divider>
      <Form.Item
        label="开启 BasicAuth"
        name="basicAuthEnabled"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      {basicAuthEnabled && (
        <>
          <Form.Item
            label="认证用户名"
            name="basicAuthUser"
            rules={[{ required: true, message: '请输入用户名' }]}
          >
            <Input placeholder="admin" />
          </Form.Item>
          <Form.Item
            label="认证密码"
            name="basicAuthPassword"
            rules={[
              {
                required: !query.data?.hasBasicAuthPassword,
                message: '请设置访问密码',
              },
            ]}
            extra={
              query.data?.hasBasicAuthPassword
                ? '已设置密码，留空则保持不变。新密码最多 72 字节。'
                : '新密码最多 72 字节。'
            }
          >
            <Input.Password placeholder="输入新密码" />
          </Form.Item>
        </>
      )}

      <Divider orientation="left" plain>
        性能优化
      </Divider>
      <Form.Item
        label="启用 Gzip 压缩"
        name="gzipEnabled"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item
        label="静态资源缓存(天)"
        name="staticCacheDays"
        extra="对 css/js/图片/字体设置浏览器缓存天数，0 表示不启用"
      >
        <InputNumber min={0} max={3650} style={{ width: 160 }} />
      </Form.Item>

      <Form.Item wrapperCol={{ offset: 6, span: 18 }}>
        <Button type="primary" htmlType="submit" loading={saving}>
          保存并重载
        </Button>
      </Form.Item>
    </Form>
  );
}
