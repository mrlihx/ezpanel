import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Descriptions,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Typography,
} from 'antd';
import { MinusCircleOutlined, PlusOutlined } from '@ant-design/icons';
import { testCronURL, type CronInput } from '../../api/cron';
import { MONO_FONT, SPACING, TERMINAL_COLORS } from '../../styles/tokens';

export default function URLFields() {
  const form = Form.useFormInstance<CronInput>();
  const method = Form.useWatch('urlMethod', form) ?? 'GET';
  const [testing, setTesting] = useState(false);
  const [result, setResult] =
    useState<Awaited<ReturnType<typeof testCronURL>>>();
  async function test() {
    const values = await form.validateFields(
      method === 'POST' ? ['url', 'urlParams'] : ['url'],
      { recursive: true },
    );
    setTesting(true);
    try {
      setResult(
        await testCronURL({
          url: values.url,
          urlMethod: method,
          userAgent: form.getFieldValue('userAgent'),
          urlParams: values.urlParams,
        }),
      );
    } finally {
      setTesting(false);
    }
  }
  return (
    <>
      <Form.Item name="urlMethod" label={translate('ui.method_of_request')}>
        <Select
          options={[{ value: 'GET' }, { value: 'POST' }]}
          style={{ maxWidth: 160 }}
        />
      </Form.Item>
      <Form.Item label={translate('ui.target_url')} required htmlFor="url">
        <Space.Compact block>
          <Form.Item
            name="url"
            noStyle
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_target_url'),
              },
            ]}
          >
            <Input placeholder="https://example.com/cron" />
          </Form.Item>
          <Button loading={testing} onClick={() => void test().catch(() => {})}>
            {translate('ui.test_access')}
          </Button>
        </Space.Compact>
      </Form.Item>
      <Form.Item name="userAgent" label="User-Agent">
        <Input
          placeholder={translate('ui.use_default_user_agent')}
          maxLength={1024}
        />
      </Form.Item>
      {method === 'POST' && (
        <Form.Item label={translate('ui.request_parameters')}>
          <Form.List name="urlParams">
            {(fields, { add, remove }) => (
              <>
                <div className="cron-url-parameters" aria-hidden="true">
                  <Typography.Text strong>
                    {translate('ui.parameter_name')}
                  </Typography.Text>
                  <Typography.Text strong>
                    {translate('ui.parameter_value')}
                  </Typography.Text>
                  <Typography.Text strong>
                    {translate('ui.actions_2')}
                  </Typography.Text>
                </div>
                {fields.map((field) => (
                  <div className="cron-url-parameters" key={field.key}>
                    <Form.Item
                      name={[field.name, 'name']}
                      rules={[
                        {
                          required: true,
                          whitespace: true,
                          message: translate(
                            'ui.please_enter_an_argument_name',
                          ),
                        },
                      ]}
                    >
                      <Input aria-label={translate('ui.parameter_name')} />
                    </Form.Item>
                    <Form.Item name={[field.name, 'value']}>
                      <Input aria-label={translate('ui.parameter_value')} />
                    </Form.Item>
                    <Button
                      aria-label={translate('ui.remove_parameters')}
                      icon={<MinusCircleOutlined />}
                      type="text"
                      danger
                      onClick={() => remove(field.name)}
                    />
                  </div>
                ))}
                <Button
                  icon={<PlusOutlined />}
                  onClick={() => add({ name: '', value: '' })}
                  disabled={fields.length >= 100}
                >
                  {translate('ui.add_parameter')}
                </Button>
              </>
            )}
          </Form.List>
        </Form.Item>
      )}
      {result && (
        <Modal
          open
          title={translate('ui.url_test_results')}
          width={720}
          footer={null}
          onCancel={() => setResult(undefined)}
        >
          <Descriptions
            size="small"
            column={2}
            items={[
              {
                key: 'time',
                label: translate('ui.response_time'),
                children: result.durationMs + translate('ui.milliseconds'),
              },
              {
                key: 'status',
                label: translate('ui.response_status'),
                children: result.statusCode
                  ? 'HTTP ' + result.statusCode
                  : translate('ui.request_failed'),
              },
            ]}
          />
          {result.error && (
            <Alert type="error" message={result.error} showIcon />
          )}
          <Typography.Text strong>
            {translate('ui.response_content')}
          </Typography.Text>
          <pre
            style={{
              maxHeight: '45vh',
              overflow: 'auto',
              whiteSpace: 'pre-wrap',
              overflowWrap: 'anywhere',
              fontFamily: MONO_FONT,
              padding: SPACING.md,
              borderRadius: 6,
              background: TERMINAL_COLORS.background,
              color: TERMINAL_COLORS.foreground,
            }}
          >
            {result.body || translate('ui.no_response_at_this_time')}
          </pre>
          {result.truncated && (
            <Typography.Text type="secondary">
              {translate('ui.the_response_content_is_shown_in_front_of')}
            </Typography.Text>
          )}
        </Modal>
      )}
    </>
  );
}
