import { t as translate } from '../../i18n';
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
    title: translate('ui.exclude_uri'),
    placeholder: translate('ui.one_uri_prefix_per_line_as_healthz'),
  },
  {
    key: 'excludeMethods',
    title: translate('ui.exclusion_of_type_of_request'),
    placeholder: translate('ui.one_http_method_per_row_e_g_options'),
  },
  {
    key: 'excludeStatusCodes',
    title: translate('ui.exclude_response_status_code'),
    placeholder: translate('ui.one_status_code_for_each_line_like_404'),
    isNumber: true,
  },
  {
    key: 'excludeExtensions',
    title: translate('ui.exclude_resource_suffix'),
    placeholder: translate('ui.one_suffix_without_dots_per_line_e_g'),
  },
  {
    key: 'excludeUas',
    title: translate('ui.exclude_user_agent'),
    placeholder: translate('ui.one_ua_keyword_per_row_e_g_eb'),
  },
  {
    key: 'excludeHosts',
    title: translate('ui.exclude_host'),
    placeholder: translate('ui.one_domain_name_per_row_e_g_international'),
  },
  {
    key: 'excludeIps',
    title: translate('ui.exclude_ip'),
    placeholder: translate('ui.connect_one_source_station_per_row_with_ip'),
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
      void message.success(translate('ui.site_monitor_global_settings_saved'));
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
          title={translate('ui.log_settings')}
          style={{ height: '100%' }}
          extra={
            <Button
              type="primary"
              size="small"
              icon={<Save size={13} />}
              loading={saveMut.isPending}
              onClick={() => logForm.submit()}
            >
              {translate('ui.save_settings')}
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
              label={translate('ui.access_log_days')}
              name="accessRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter={translate('ui.days_3')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.access_log_storage_limit')}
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
              label={translate('ui.slow_log_saving_days')}
              name="slowRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter={translate('ui.days_3')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.slow_log_storage_limit')}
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
              label={translate('ui.slow_request_time')}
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
              label={translate('ui.session_logs_saved_days')}
              name="sessionRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter={translate('ui.days_3')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.session_log_storage_limit')}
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
              label={translate('ui.error_log_saving_days')}
              name="errorRetentionDays"
              style={{ marginBottom: 12 }}
            >
              <InputNumber
                min={1}
                max={3650}
                addonAfter={translate('ui.days_3')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.error_log_storage_cap')}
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
        <Card
          size="small"
          title={translate('ui.exclude_rule_settings')}
          style={{ height: '100%' }}
        >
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
                      {translate('ui.configured_2')}
                      {items.length}
                      {translate('ui.item')}
                    </Tag>
                    <Button
                      size="small"
                      icon={<SettingsIcon size={13} />}
                      onClick={() => openExcludeModal(item.key)}
                    >
                      {translate('ui.settings_2')}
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
        title={
          activeMeta
            ? translate('ui.settings_3', activeMeta.title)
            : translate('ui.settings_2')
        }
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
              {translate('ui.a_rule_is_entered_in_each_line_and')}
            </Typography.Text>
          </Space>
        </Flex>
      </Modal>
    </Row>
  );
}
