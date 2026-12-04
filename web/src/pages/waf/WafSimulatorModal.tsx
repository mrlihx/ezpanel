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
      setError(e instanceof Error ? e.message : '测试失败');
    } finally {
      setTesting(false);
    }
  };

  return (
    <Modal
      title="WAF 规则模拟器"
      open={open}
      centered
      width={640}
      onCancel={onClose}
      footer={[
        <Button key="close" onClick={onClose}>
          关闭
        </Button>,
        <Button
          key="test"
          type="primary"
          loading={testing}
          onClick={() => form.submit()}
        >
          立即模拟测试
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
        <Form.Item label="目标站点" name="siteId">
          <Select
            allowClear
            placeholder="全局规则（不限定站点）"
            options={[
              { label: '全局规则（默认）', value: '' },
              ...(sitesQuery.data?.list ?? []).map((s) => ({
                label: s.name,
                value: s.siteId,
              })),
            ]}
          />
        </Form.Item>
        <Form.Item label="请求方法" name="method">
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
          label="请求 URI"
          name="uri"
          rules={[{ required: true, message: '请输入 URI' }]}
        >
          <Input placeholder="/api/login" />
        </Form.Item>
        <Form.Item label="Query 参数" name="query">
          <Input placeholder="id=1&name=test" />
        </Form.Item>
        <Form.Item label="来源 IP" name="ip">
          <Input placeholder="例如 1.2.3.4" />
        </Form.Item>
        <Form.Item label="User-Agent" name="userAgent">
          <Input placeholder="Mozilla/5.0 ..." />
        </Form.Item>
        <Form.Item label="请求体 (Body)" name="body">
          <Input.TextArea rows={2} placeholder="可选 POST Body 内容" />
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
            <Descriptions.Item label="命中结果">
              <Tag
                color={
                  !result.matched || result.action === 'allow'
                    ? 'success'
                    : result.action === 'observe'
                      ? 'warning'
                      : 'error'
                }
              >
                {result.matched ? '已命中' : '未命中'}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="执行动作">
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
                  ? '放行 (allow)'
                  : result.action === 'observe'
                    ? '仅观察 (observe)'
                    : '拦截 (block)'}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="规则分组">
              {result.ruleGroup || '-'}
            </Descriptions.Item>
            <Descriptions.Item label="规则名称">
              {result.ruleName || result.ruleId || '-'}
            </Descriptions.Item>
            <Descriptions.Item label="详细说明" span={2}>
              {result.detail}
            </Descriptions.Item>
          </Descriptions>
        </div>
      )}
    </Modal>
  );
}
