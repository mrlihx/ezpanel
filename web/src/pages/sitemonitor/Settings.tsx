import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Row,
  Skeleton,
  Space,
  Tag,
  Typography,
  theme,
} from 'antd';
import { Save, Settings as SettingsIcon } from 'lucide-react';
import {
  getMonitorSettings,
  saveMonitorSettings,
  type MonitorGlobalSettings,
} from '../../api/siteMonitor';
import { SPACING } from '../../styles/tokens';

type ExcludeKey = keyof MonitorGlobalSettings['excludeRules'];

const EXCLUDE_META: {
  key: ExcludeKey;
  title: string;
  placeholder: string;
  isNumber?: boolean;
}[] = [
  {
    key: 'excludeUris',
    title: '排除 URI',
    placeholder: '每行一个 URI 前缀，如 /healthz',
  },
  {
    key: 'excludeMethods',
    title: '排除请求类型',
    placeholder: '每行一个 HTTP 方法，如 OPTIONS',
  },
  {
    key: 'excludeStatusCodes',
    title: '排除响应状态码',
    placeholder: '每行一个状态码，如 404',
    isNumber: true,
  },
  {
    key: 'excludeExtensions',
    title: '排除资源后缀',
    placeholder: '每行一个后缀（不含点），如 css、js、png',
  },
  {
    key: 'excludeUas',
    title: '排除 User-Agent',
    placeholder: '每行一个 UA 关键词，如 ELB-HealthChecker',
  },
  {
    key: 'excludeHosts',
    title: '排除 Host',
    placeholder: '每行一个域名，如 internal.example.com',
  },
  {
    key: 'excludeIps',
    title: '排除 IP',
    placeholder: '每行一个源站连接 IP，如 127.0.0.1',
  },
];

export default function Settings() {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const queryClient = useQueryClient();
  const [excludeModal, setExcludeModal] = useState<ExcludeKey | null>(null);
  const [modalText, setModalText] = useState('');
  const [logForm] = Form.useForm<MonitorGlobalSettings['logSettings']>();

  const { data, isLoading } = useQuery({
    queryKey: ['monitor-settings'],
    queryFn: getMonitorSettings,
  });

  useEffect(() => {
    if (data?.logSettings) {
      logForm.setFieldsValue(data.logSettings);
    }
  }, [data?.logSettings, logForm]);

  const saveMut = useMutation({
    mutationFn: saveMonitorSettings,
    onSuccess: (next) => {
      queryClient.setQueryData(['monitor-settings'], next);
      void message.success('网站监控全局设置已保存');
    },
  });

  if (isLoading || !data) {
    return <Skeleton active paragraph={{ rows: 10 }} />;
  }

  const openExcludeModal = (key: ExcludeKey) => {
    const arr = data.excludeRules[key] ?? [];
    setModalText(arr.map(String).join('\n'));
    setExcludeModal(key);
  };

  const saveExcludeModal = () => {
    if (!excludeModal) return;
    const lines = modalText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    const meta = EXCLUDE_META.find((m) => m.key === excludeModal);
    const next: MonitorGlobalSettings = structuredClone(data);
    if (meta?.isNumber) {
      next.excludeRules[excludeModal] = lines
        .map((s) => Number(s))
        .filter((n) => Number.isInteger(n) && n > 0) as never;
    } else {
      next.excludeRules[excludeModal] = lines as never;
    }
    setExcludeModal(null);
    saveMut.mutate(next);
  };

  const activeMeta = EXCLUDE_META.find((m) => m.key === excludeModal);

  return (
    <Row gutter={[SPACING.lg, SPACING.lg]}>
      {/* 左侧：日志设置（同类型日志不加分隔符，标题与编辑框同行） */}
      <Col xs={24} lg={12}>
        <Card
          size="small"
          title="日志设置"
          style={{ height: '100%' }}
          extra={
            <Button
              type="primary"
              size="small"
              icon={<Save size={13} />}
              loading={saveMut.isPending}
              onClick={() => logForm.submit()}
            >
              保存设置
            </Button>
          }
        >
          <Form
            form={logForm}
            layout="horizontal"
            labelAlign="left"
            labelCol={{ span: 9 }}
            wrapperCol={{ span: 15 }}
            initialValues={data.logSettings}
            onFinish={(vals) => {
              saveMut.mutate({ ...data, logSettings: vals });
            }}
          >
            <Form.Item
              label="访问日志保存天数"
              name="accessRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter="天"
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label="访问日志存储上限"
              name="accessMaxSizeGB"
              style={{ marginBottom: 16 }}
            >
              <InputNumber
                min={1}
                max={1000}
                addonAfter="GB"
                style={{ width: '100%' }}
              />
            </Form.Item>

            <Form.Item
              label="慢日志保存天数"
              name="slowRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter="天"
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label="慢日志存储上限"
              name="slowMaxSizeMB"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={10}
                max={102400}
                addonAfter="MB"
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label="慢请求时间"
              name="slowThresholdMs"
              style={{ marginBottom: 16 }}
            >
              <InputNumber
                min={50}
                max={60000}
                addonAfter="ms"
                style={{ width: '100%' }}
              />
            </Form.Item>

            <Form.Item
              label="会话日志保存天数"
              name="sessionRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter="天"
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label="会话日志存储上限"
              name="sessionMaxSizeMB"
              style={{ marginBottom: 16 }}
            >
              <InputNumber
                min={10}
                max={102400}
                addonAfter="MB"
                style={{ width: '100%' }}
              />
            </Form.Item>

            <Form.Item
              label="错误日志保存天数"
              name="errorRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter="天"
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label="错误日志存储上限"
              name="errorMaxSizeMB"
              style={{ marginBottom: 0 }}
            >
              <InputNumber
                min={10}
                max={102400}
                addonAfter="MB"
                style={{ width: '100%' }}
              />
            </Form.Item>
          </Form>
        </Card>
      </Col>

      {/* 右侧：排除规则设置 */}
      <Col xs={24} lg={12}>
        <Card size="small" title="排除规则设置" style={{ height: '100%' }}>
          <Flex vertical gap={0}>
            {EXCLUDE_META.map((item, idx) => {
              const items = data.excludeRules[item.key] ?? [];
              return (
                <Flex
                  key={item.key}
                  justify="space-between"
                  align="center"
                  gap={12}
                  style={{
                    padding: '12px 0',
                    borderBottom:
                      idx === EXCLUDE_META.length - 1
                        ? 'none'
                        : `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <Typography.Text strong style={{ minWidth: 120 }}>
                    {item.title}
                  </Typography.Text>
                  <Flex
                    align="center"
                    gap={8}
                    style={{ flex: 1 }}
                    justify="end"
                  >
                    <Tag style={{ marginRight: 0 }}>
                      已配置 {items.length} 项
                    </Tag>
                    <Button
                      size="small"
                      icon={<SettingsIcon size={13} />}
                      onClick={() => openExcludeModal(item.key)}
                    >
                      设置
                    </Button>
                  </Flex>
                </Flex>
              );
            })}
          </Flex>
        </Card>
      </Col>

      <Modal
        open={!!excludeModal}
        title={activeMeta ? `设置${activeMeta.title}` : '设置'}
        onCancel={() => setExcludeModal(null)}
        onOk={saveExcludeModal}
        confirmLoading={saveMut.isPending}
        destroyOnClose
      >
        <Flex align="flex-start" gap={12}>
          <Typography.Text strong style={{ width: 100, paddingTop: 4 }}>
            {activeMeta?.title}：
          </Typography.Text>
          <Space direction="vertical" style={{ flex: 1 }} size={6}>
            <Input.TextArea
              rows={7}
              value={modalText}
              onChange={(e) => setModalText(e.target.value)}
              placeholder={activeMeta?.placeholder}
            />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              每行填写一条规则，保存后自动生效。
            </Typography.Text>
          </Space>
        </Flex>
      </Modal>
    </Row>
  );
}
