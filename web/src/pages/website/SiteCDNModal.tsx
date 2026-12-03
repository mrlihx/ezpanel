import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Flex, Form, Modal, Space, Switch } from 'antd';
import {
  resetSiteCDN,
  saveSiteCDN,
  siteCDNConfig,
  type SiteCDNConfig,
} from '../../api/website';
import ClientIPHeaderSelect, {
  DEFAULT_CLIENT_IP_HEADER,
} from '../../components/ClientIPHeaderSelect';
import { SPACING } from '../../styles/tokens';

export default function SiteCDNModal({
  id,
  enableOnOpen = false,
  onClose,
}: {
  id: string;
  enableOnOpen?: boolean;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<SiteCDNConfig>();
  const enabled = Form.useWatch('enabled', form);
  const queryKey = ['website-log-cdn', id];
  const settings = useQuery({
    queryKey,
    queryFn: () => siteCDNConfig(id),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const save = useMutation({
    mutationFn: (values?: SiteCDNConfig) =>
      values
        ? saveSiteCDN(id, {
            enabled: values.enabled,
            header: (values.header ?? '').trim(),
          })
        : resetSiteCDN(id),
    onSuccess: async (_, values) => {
      void message.success(
        values ? '站点 CDN 设置已保存' : '已恢复默认 CDN 设置',
      );
      await client.invalidateQueries({ queryKey: ['monitor-sites'] });
      onClose();
    },
  });
  const data = settings.data;
  const active = enabled ?? (enableOnOpen || data?.config.enabled);

  return (
    <Modal
      open
      title="CDN 来源 IP 解析"
      okText="保存"
      width={600}
      confirmLoading={save.isPending}
      loading={settings.isPending}
      okButtonProps={{ disabled: !data }}
      cancelButtonProps={{ disabled: save.isPending }}
      closable={!save.isPending}
      maskClosable={!save.isPending}
      keyboard={!save.isPending}
      onCancel={onClose}
      onOk={() => form.submit()}
      footer={(_, { OkBtn, CancelBtn }) => (
        <Flex justify="space-between" align="center" gap={SPACING.sm} wrap>
          <div>
            {data && !data.inherited && (
              <Button
                type="link"
                disabled={save.isPending}
                onClick={() => save.mutate(undefined)}
              >
                恢复默认
              </Button>
            )}
          </div>
          <Space>
            <CancelBtn />
            <OkBtn />
          </Space>
        </Flex>
      )}
    >
      {settings.isError && (
        <Alert
          type="error"
          showIcon
          message={settings.error.message}
          action={
            <Button size="small" onClick={() => void settings.refetch()}>
              重试
            </Button>
          }
        />
      )}
      {save.isError && (
        <Alert
          showIcon
          type="error"
          message={save.error.message}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      {data && (
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: '116px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          disabled={save.isPending}
          initialValues={{
            ...data.config,
            enabled: enableOnOpen || data.config.enabled,
            header: data.config.header || DEFAULT_CLIENT_IP_HEADER,
          }}
          onFinish={(values: SiteCDNConfig) => save.mutate(values)}
        >
          <Form.Item
            name="enabled"
            label="启用解析"
            valuePropName="checked"
            extra="用于当前站点的访问日志和网站监控。"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            name="header"
            label="来源请求头"
            rules={[
              {
                required: active,
                whitespace: true,
                message: '请选择或输入来源请求头',
              },
            ]}
          >
            <ClientIPHeaderSelect
              disabled={!active || save.isPending}
              placeholder="选择或输入 CDN 写入的请求头"
            />
          </Form.Item>
        </Form>
      )}
    </Modal>
  );
}
