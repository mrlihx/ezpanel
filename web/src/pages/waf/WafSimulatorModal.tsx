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
  Tag,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  listWAFSiteOptions,
  simulateWAFRule,
  type WAFSimulateInput,
  type WAFRuleSimulateResult,
} from '../../api/waf';
import { SPACING } from '../../styles/tokens';

type Props = {
  open: boolean;
  onClose: () => void;
};

export default function WafSimulatorModal({ open, onClose }: Props) {
  const [form] = Form.useForm<WAFSimulateInput>();
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<WAFRuleSimulateResult | null>(null);
  const [error, setError] = useState('');

  const sitesQuery = useQuery({
    queryKey: ['waf-site-options'],
    queryFn: listWAFSiteOptions,
    enabled: open,
  });

  const handleTest = async (values: WAFSimulateInput) => {
    setTesting(true);
    setError('');
    try {
      const res = await simulateWAFRule({
        siteId: values.siteId || '',
        method: values.method || 'GET',
        uri: values.uri || '/',
        query: values.query || '',
        userAgent: values.userAgent || '',
        ip: values.ip || '',
        body: values.body || '',
      });
      setResult(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : translate('ui.test_failed'));
    } finally {
      setTesting(false);
    }
  };

  return (
    <Modal
      title={translate('ui.waf_rules_simulator')}
      open={open}
      centered
      width={640}
      onCancel={onClose}
      footer={[
        <Button key="close" onClick={onClose}>
          {translate('ui.close_2')}
        </Button>,
        <Button
          key="test"
          type="primary"
          loading={testing}
          onClick={() => form.submit()}
        >
          {translate('ui.run_simulation')}
        </Button>,
      ]}
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ span: 6 }}
        wrapperCol={{ span: 18 }}
        initialValues={{
          siteId: '',
          method: 'GET',
          uri: '/index.php',
          query: 'id=1 UNION SELECT 1,2,3',
          userAgent: 'Mozilla/5.0',
          ip: '8.8.8.8',
          body: '',
        }}
        onFinish={handleTest}
      >
        <Form.Item label={translate('ui.target_site')} name="siteId">
          <Select
            allowClear
            placeholder={translate('ui.global_rules_unlimited_sites')}
            options={[
              { label: translate('ui.global_rule_default'), value: '' },
              ...(sitesQuery.data?.list ?? []).map((s) => ({
                label: s.name,
                value: s.siteId,
              })),
            ]}
          />
        </Form.Item>
        <Form.Item label={translate('ui.method_of_request_2')} name="method">
          <Select
            options={[
              'GET',
              'POST',
              'PUT',
              'DELETE',
              'HEAD',
              'OPTIONS',
              'PATCH',
            ].map((m) => ({ label: m, value: m }))}
          />
        </Form.Item>
        <Form.Item
          label={translate('ui.request_uri')}
          name="uri"
          rules={[
            { required: true, message: translate('ui.please_enter_uri') },
          ]}
        >
          <Input placeholder="/api/login" />
        </Form.Item>
        <Form.Item label={translate('ui.query_arguments')} name="query">
          <Input placeholder="id=1&name=test" />
        </Form.Item>
        <Form.Item label={translate('ui.source_ip')} name="ip">
          <Input placeholder={translate('ui.example_1_2_3_4')} />
        </Form.Item>
        <Form.Item label="User-Agent" name="userAgent">
          <Input placeholder="Mozilla/5.0 ..." />
        </Form.Item>
        <Form.Item label={translate('ui.requester_body')} name="body">
          <Input.TextArea
            rows={2}
            placeholder={translate('ui.optional_post_body_content')}
          />
        </Form.Item>
      </Form>

      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginTop: SPACING.md }}
        />
      )}

      {result && (
        <div style={{ marginTop: SPACING.md }}>
          <Descriptions bordered size="small" column={2}>
            <Descriptions.Item label={translate('ui.hit_results')}>
              <Tag
                color={
                  !result.matched || result.action === 'allow'
                    ? 'success'
                    : result.action === 'observe'
                      ? 'warning'
                      : 'error'
                }
              >
                {result.matched
                  ? translate('ui.hit')
                  : translate('ui.i_didn_t_hit_him')}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.execute_action')}>
              <Tag
                color={
                  result.action === 'allow'
                    ? 'green'
                    : result.action === 'observe'
                      ? 'orange'
                      : 'red'
                }
              >
                {result.action === 'allow'
                  ? translate('ui.release_allow')
                  : result.action === 'observe'
                    ? translate('ui.observe_only_observe')
                    : translate('ui.interception_block')}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.rule_group')}>
              {result.ruleGroup || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.rule_name')}>
              {result.ruleName || result.ruleId || '-'}
            </Descriptions.Item>
            <Descriptions.Item
              label={translate('ui.detailed_description')}
              span={2}
            >
              {result.detail}
            </Descriptions.Item>
          </Descriptions>
        </div>
      )}
    </Modal>
  );
}
