import { t as translate } from '../../i18n';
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
      void message.success(translate('ui.credible_proxy_settings_saved'));
      onClose();
    },
  });
  const config = query.data;

  return (
    <Modal
      open
      title={translate('ui.trusted_proxies')}
      width={620}
      okText={translate('ui.save_2')}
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
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      {config && (
        <Flex vertical gap={SPACING.md}>
          <Flex vertical gap={SPACING.xs}>
            <Typography.Text strong>
              {translate('ui.internal_cdn')}
            </Typography.Text>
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
                  <Tag color="success">
                    {item.ranges.length}
                    {translate('ui.network')}
                  </Tag>
                ) : (
                  <Tag color="warning">{translate('ui.list_expired')}</Tag>
                )}
              </Flex>
            ))}
          </Flex>
          <Typography.Text strong>
            {translate('ui.custom_agent')}
          </Typography.Text>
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
              label={translate('ui.source_address')}
              extra={translate('ui.one_proxy_ip_or_web_section_per_row')}
            >
              <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
            </Form.Item>
            <Form.Item
              name="header"
              label={translate('ui.visitor_ip_header')}
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: translate(
                    'ui.please_select_or_enter_a_header_for_the',
                  ),
                },
              ]}
              extra={translate(
                'ui.please_ensure_that_the_custom_agent_overwrites_the',
              )}
            >
              <ClientIPHeaderSelect
                placeholder={translate(
                  'ui.select_or_enter_the_header_of_the_visitor',
                )}
              />
            </Form.Item>
          </Form>
          <Typography.Text type="secondary">
            {translate('ui.when_the_source_address_is_empty_the_selected')}
          </Typography.Text>
        </Flex>
      )}
    </Modal>
  );
}
