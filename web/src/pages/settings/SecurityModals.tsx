import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Select,
  Typography,
} from 'antd';
import { MONO_FONT, SPACING } from '../../styles/tokens';

export const UNAUTH_STATUS_OPTIONS = [
  { value: 404, label: translate('ui.404_not_found_default') },
  { value: 403, label: translate('http_status.forbidden') },
  { value: 401, label: translate('http_status.unauthorized') },
  { value: 444, label: translate('ui.444_closed_connection_no_response') },
  { value: 500, label: translate('http_status.internal_error') },
  { value: 502, label: translate('http_status.bad_gateway') },
  { value: 503, label: translate('http_status.service_unavailable') },
  { value: 200, label: translate('http_status.success') },
];

export function formatUnauthSummary(status: number, html: string) {
  const option = UNAUTH_STATUS_OPTIONS.find((item) => item.value === status);
  const label = option ? option.label : String(status || 404);
  if (status !== 444 && html.trim()) {
    return translate('ui.calculated_html', label);
  }
  return label;
}

export function parseUserAgentList(raw: string) {
  return raw
    .split(/[\r\n]+/)
    .map((item) => item.trim())
    .filter(Boolean);
}

export function UnauthResponseModal({
  open,
  unauthStatus,
  unauthHtml,
  saving,
  onSave,
  onClose,
}: {
  open: boolean;
  unauthStatus: number;
  unauthHtml: string;
  saving: boolean;
  onSave: (values: {
    unauthStatus: number;
    unauthHtml: string;
  }) => Promise<void>;
  onClose: () => void;
}) {
  const [form] = Form.useForm<{ unauthStatus: number; unauthHtml: string }>();
  const status = Form.useWatch('unauthStatus', form) ?? unauthStatus;
  return (
    <Modal
      open={open}
      title={translate('ui.uncertified_response_status')}
      width={600}
      okText={translate('ui.save_2')}
      confirmLoading={saving}
      destroyOnHidden
      onCancel={onClose}
      onOk={() => form.submit()}
    >
      <Form
        form={form}
        layout="horizontal"
        labelAlign="left"
        labelCol={{ flex: '108px' }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={{ unauthStatus: unauthStatus || 404, unauthHtml }}
        onFinish={(values) =>
          void onSave({
            unauthStatus: values.unauthStatus ?? 404,
            unauthHtml: values.unauthHtml ?? '',
          })
        }
      >
        <Form.Item
          label={translate('ui.response_status')}
          name="unauthStatus"
          extra={translate(
            'ui.the_http_status_code_returned_when_the_security',
          )}
          style={status === 444 ? { marginBottom: 0 } : undefined}
        >
          <Select style={{ width: '100%' }} options={UNAUTH_STATUS_OPTIONS} />
        </Form.Item>
        {status !== 444 && (
          <Form.Item
            label={translate('ui.custom_html')}
            name="unauthHtml"
            extra={translate(
              'ui.optional_uncertified_requests_return_the_html_page_after',
            )}
            style={{ marginBottom: 0 }}
          >
            <Input.TextArea
              rows={7}
              style={{ width: '100%', fontFamily: MONO_FONT }}
              placeholder="<!doctype html><html><body><h1>404 Not Found</h1></body></html>"
            />
          </Form.Item>
        )}
      </Form>
    </Modal>
  );
}

export function UserAgentModal({
  open,
  userAgentEnabled,
  userAgentAllow,
  saving,
  onSave,
  onClose,
}: {
  open: boolean;
  userAgentEnabled: boolean;
  userAgentAllow: string;
  saving: boolean;
  onSave: (values: {
    userAgentEnabled: boolean;
    userAgentAllow: string;
  }) => Promise<void>;
  onClose: () => void;
}) {
  const [items, setItems] = useState<string[]>(() =>
    parseUserAgentList(userAgentAllow),
  );
  const [draft, setDraft] = useState('');

  const addToken = (raw: string) => {
    const next = parseUserAgentList(raw);
    if (!next.length) return;
    setItems((prev) => [...new Set([...prev, ...next])]);
  };

  return (
    <Modal
      open={open}
      title={translate('ui.user_agent_limit')}
      width={560}
      okText={translate('ui.save_2')}
      confirmLoading={saving}
      destroyOnHidden
      onCancel={onClose}
      onOk={() =>
        void onSave({
          userAgentEnabled: items.length > 0 ? true : userAgentEnabled,
          userAgentAllow: items.join('\n'),
        })
      }
    >
      <Flex vertical gap={SPACING.md}>
        <Alert
          type="info"
          showIcon
          message={translate('ui.when_enabled_only_the_user_agent_client_with')}
        />
        <Flex gap={SPACING.xs}>
          <Input
            value={draft}
            placeholder={translate('ui.enter_permitted_user_agent_keywords')}
            onChange={(e) => setDraft(e.target.value)}
            onPressEnter={() => {
              addToken(draft);
              setDraft('');
            }}
          />
          <Button
            onClick={() => {
              addToken(draft);
              setDraft('');
            }}
          >
            {translate('ui.add_2')}
          </Button>
          <Button
            onClick={() => addToken(navigator.userAgent)}
            title={navigator.userAgent}
          >
            {translate('ui.fill_in_the_current_browser')}
          </Button>
        </Flex>
        <div
          style={{
            border: '1px solid var(--ant-color-border-secondary)',
            borderRadius: 8,
            overflow: 'hidden',
          }}
        >
          <Flex
            justify="space-between"
            align="center"
            style={{
              padding: '8px 12px',
              borderBottom: '1px solid var(--ant-color-border-secondary)',
              background: 'var(--ant-color-fill-quaternary)',
            }}
          >
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {translate('ui.allow_lists_total')}
              {items.length}
              {translate('ui.item_2')}
            </Typography.Text>
            {items.length > 0 && (
              <Button
                type="link"
                size="small"
                danger
                style={{ padding: 0, height: 'auto' }}
                onClick={() => setItems([])}
              >
                {translate('ui.clear_3')}
              </Button>
            )}
          </Flex>
          <div style={{ maxHeight: 260, overflowY: 'auto' }}>
            {items.length === 0 ? (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={translate(
                  'ui.no_user_agent_rule_please_add_first',
                )}
                style={{ marginBlock: SPACING.md }}
              />
            ) : (
              items.map((item, idx) => (
                <Flex
                  key={item}
                  justify="space-between"
                  align="center"
                  gap={SPACING.sm}
                  style={{
                    padding: '8px 12px',
                    borderBottom:
                      idx === items.length - 1
                        ? 'none'
                        : '1px solid var(--ant-color-border-secondary)',
                  }}
                >
                  <Typography.Text
                    style={{
                      flex: 1,
                      minWidth: 0,
                      overflowWrap: 'anywhere',
                      fontFamily: MONO_FONT,
                      fontSize: 12,
                    }}
                  >
                    {item}
                  </Typography.Text>
                  <Button
                    type="link"
                    size="small"
                    danger
                    style={{ flexShrink: 0, paddingInline: 4 }}
                    onClick={() =>
                      setItems((prev) => prev.filter((x) => x !== item))
                    }
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Flex>
              ))
            )}
          </div>
        </div>
      </Flex>
    </Modal>
  );
}
