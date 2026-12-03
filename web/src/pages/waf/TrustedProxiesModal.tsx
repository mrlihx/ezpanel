import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  Space,
  Tag,
  Typography,
} from 'antd';
import { getWAFTrustedProxies, saveWAFTrustedProxies } from '../../api/waf';
import ClientIPHeaderSelect, {
  DEFAULT_CLIENT_IP_HEADER,
} from '../../components/ClientIPHeaderSelect';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import './TrustedProxiesModal.css';

type Values = { ranges: string; header: string };

export default function TrustedProxiesModal({
  onClose,
}: {
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<Values>();
  const [openedAt] = useState(Date.now);
  const queryKey = ['waf-trusted-proxies'];
  const query = useQuery({ queryKey, queryFn: getWAFTrustedProxies });
  const save = useMutation({
    mutationFn: ({ ranges, header }: Values) =>
      saveWAFTrustedProxies({
        header: header.trim(),
        ranges: ranges
          .split(/\r?\n/)
          .map((line) => line.trim())
          .filter(Boolean),
      }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey });
      void message.success('可信代理设置已保存');
      onClose();
    },
  });
  const config = query.data;

  return (
    <Modal
      open
      title="可信代理"
      width={620}
      okText="保存"
      confirmLoading={save.isPending}
      loading={query.isPending}
      okButtonProps={{ disabled: !config }}
      onOk={() => form.submit()}
      onCancel={onClose}
    >
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={query.error.message}
          action={
            <Button size="small" onClick={() => void query.refetch()}>
              重试
            </Button>
          }
        />
      )}
      {config && (
        <Flex vertical gap={SPACING.md}>
          <Flex vertical gap={SPACING.xs}>
            <Typography.Text strong>内置 CDN</Typography.Text>
            {config.builtins.map((item) => (
              <Flex
                key={item.provider}
                justify="space-between"
                align="center"
                wrap
                gap={SPACING.xs}
              >
                <Space wrap>
                  <Typography.Text>{item.provider}</Typography.Text>
                  <Typography.Text
                    type="secondary"
                    style={{ fontFamily: MONO_FONT }}
                  >
                    {item.header}
                  </Typography.Text>
                </Space>
                {item.expiresAt * 1000 > openedAt ? (
                  <Tag color="success">{item.ranges.length} 个网段</Tag>
                ) : (
                  <Tag color="warning">名单已过期</Tag>
                )}
              </Flex>
            ))}
          </Flex>
          <Typography.Text strong>自定义代理</Typography.Text>
          <Form
            form={form}
            className="waf-trusted-proxies-form"
            layout="horizontal"
            labelAlign="left"
            labelWrap
            colon={false}
            initialValues={{
              header: config.custom.header || DEFAULT_CLIENT_IP_HEADER,
              ranges: config.custom.ranges.join('\n'),
            }}
            disabled={save.isPending}
            onFinish={(values: Values) => save.mutate(values)}
          >
            <Form.Item
              name="ranges"
              label="来源地址"
              extra="每行一个代理 IP 或网段。"
            >
              <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
            </Form.Item>
            <Form.Item
              name="header"
              label="访客 IP 请求头"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: '请选择或输入访客 IP 请求头',
                },
              ]}
              extra="请确保自定义代理覆盖写入该请求头。"
            >
              <ClientIPHeaderSelect placeholder="选择或输入访客 IP 请求头" />
            </Form.Item>
          </Form>
          <Typography.Text type="secondary">
            来源地址留空时，所选请求头在 WAF
            日志中标为未核验。填写后，来自这些地址的请求可按该头执行 WAF 的 IP
            规则。内置 CDN 继续按官方名单核验。
          </Typography.Text>
        </Flex>
      )}
    </Modal>
  );
}
