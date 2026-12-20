import { bi, t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  InputNumber,
  Select,
  Spin,
  Switch,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { saveSiteTrafficLimit, siteExtras } from '../../api/website';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { SPACING } from '../../styles/tokens';

type Props = {
  id: string;
  manageable: boolean;
  onSaved: () => void;
};

type Preset = {
  key: string;
  label: string;
  perServer: number;
  perIP: number;
  rateKB: number;
};

const TRAFFIC_PRESETS: Preset[] = [
  {
    key: 'forum',
    label: bi('论坛 / 博客', 'Forum / Blog'),
    perServer: 300,
    perIP: 25,
    rateKB: 512,
  },
  {
    key: 'image',
    label: bi('图片站', 'Image Hosting'),
    perServer: 200,
    perIP: 10,
    rateKB: 1024,
  },
  {
    key: 'download',
    label: bi('下载站', 'Download Site'),
    perServer: 50,
    perIP: 3,
    rateKB: 2048,
  },
  {
    key: 'shop',
    label: bi('商城 / 电商', 'E-Commerce'),
    perServer: 500,
    perIP: 20,
    rateKB: 2048,
  },
  {
    key: 'portal',
    label: bi('门户 / 资讯', 'Portal / News'),
    perServer: 400,
    perIP: 15,
    rateKB: 1024,
  },
  {
    key: 'corp',
    label: bi('企业官网', 'Corporate Site'),
    perServer: 60,
    perIP: 10,
    rateKB: 512,
  },
  {
    key: 'video',
    label: bi('视频 / 流媒体', 'Video / Streaming'),
    perServer: 150,
    perIP: 4,
    rateKB: 4096,
  },
];

function matchPreset(perServer: number, perIP: number, rateKB: number): string {
  const found = TRAFFIC_PRESETS.find(
    (p) =>
      p.perServer === perServer && p.perIP === perIP && p.rateKB === rateKB,
  );
  return found ? found.key : 'custom';
}

type FormValues = {
  enabled: boolean;
  preset: string;
  perServer: number;
  perIP: number;
  rateKB: number;
};

export default function SiteTrafficLimitPanel({
  id,
  manageable,
  onSaved,
}: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const query = useQuery({
    queryKey: ['website-extras', id],
    queryFn: () => siteExtras(id),
  });

  const enabled = Form.useWatch('enabled', form);

  useEffect(() => {
    if (!query.data) return;
    const isFreshDefault =
      !query.data.trafficLimitEnabled &&
      !query.data.trafficPerServer &&
      !query.data.trafficPerIP &&
      !query.data.trafficRateKB;
    const perServer = isFreshDefault ? 300 : (query.data.trafficPerServer ?? 0);
    const perIP = isFreshDefault ? 25 : (query.data.trafficPerIP ?? 0);
    const rateKB = isFreshDefault ? 512 : (query.data.trafficRateKB ?? 0);
    form.setFieldsValue({
      enabled: Boolean(query.data.trafficLimitEnabled),
      preset: matchPreset(perServer, perIP, rateKB),
      perServer,
      perIP,
      rateKB,
    });
  }, [form, query.data]);

  const onFinish = async (values: FormValues) => {
    setSaving(true);
    setError('');
    try {
      const enabledNow = Boolean(values.enabled);
      await saveSiteTrafficLimit(id, {
        enabled: enabledNow,
        perServer: enabledNow
          ? Number(values.perServer ?? 0)
          : Number(query.data?.trafficPerServer ?? 0),
        perIP: enabledNow
          ? Number(values.perIP ?? 0)
          : Number(query.data?.trafficPerIP ?? 0),
        rateKB: enabledNow
          ? Number(values.rateKB ?? 0)
          : Number(query.data?.trafficRateKB ?? 0),
      });
      void message.success(
        bi(
          '流量限制设置已保存并生效',
          'Traffic limit settings saved and applied',
        ),
      );
      void query.refetch();
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : translate('ui.save_failed'));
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
          query.error instanceof Error
            ? query.error.message
            : translate('ui.loading_failed')
        }
        action={
          <Button onClick={() => void query.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  }

  return (
    <ApplicationSettingsForm
      form={form}
      disabled={!manageable}
      onValuesChange={(changed, all) => {
        if (
          'perServer' in changed ||
          'perIP' in changed ||
          'rateKB' in changed
        ) {
          form.setFieldValue(
            'preset',
            matchPreset(
              Number(all.perServer ?? 0),
              Number(all.perIP ?? 0),
              Number(all.rateKB ?? 0),
            ),
          );
        }
      }}
      onFinish={(values) => void onFinish(values as FormValues)}
    >
      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      <Form.Item
        name="enabled"
        label={bi('启用流量限制', 'Enable Traffic Limit')}
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      {enabled && (
        <>
          <Form.Item name="preset" label={bi('限制方案', 'Preset')}>
            <Select
              style={{ width: 220 }}
              options={[
                ...TRAFFIC_PRESETS.map((p) => ({
                  value: p.key,
                  label: p.label,
                })),
                { value: 'custom', label: bi('自定义', 'Custom') },
              ]}
              onChange={(key) => {
                const found = TRAFFIC_PRESETS.find((p) => p.key === key);
                if (found) {
                  form.setFieldsValue({
                    perServer: found.perServer,
                    perIP: found.perIP,
                    rateKB: found.rateKB,
                  });
                }
              }}
            />
          </Form.Item>
          <Form.Item label={bi('并发限制', 'Concurrency Limit')} required>
            <Flex align="center" gap={12} wrap="wrap">
              <Form.Item
                name="perServer"
                noStyle
                rules={[
                  {
                    required: true,
                    message: bi(
                      '请填写并发限制',
                      'Please enter concurrency limit',
                    ),
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  max={100000}
                  precision={0}
                  style={{ width: 220 }}
                />
              </Form.Item>
              <Typography.Text type="secondary">
                {bi(
                  '限制当前站点最大并发数（0 为不限制）',
                  'Max concurrent connections for this site (0 = unlimited)',
                )}
              </Typography.Text>
            </Flex>
          </Form.Item>
          <Form.Item label={bi('单 IP 限制', 'Per-IP Limit')} required>
            <Flex align="center" gap={12} wrap="wrap">
              <Form.Item
                name="perIP"
                noStyle
                rules={[
                  {
                    required: true,
                    message: bi(
                      '请填写单 IP 限制',
                      'Please enter per-IP limit',
                    ),
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  max={100000}
                  precision={0}
                  style={{ width: 220 }}
                />
              </Form.Item>
              <Typography.Text type="secondary">
                {bi(
                  '限制单个 IP 访问最大并发数（0 为不限制）',
                  'Max concurrent connections per IP (0 = unlimited)',
                )}
              </Typography.Text>
            </Flex>
          </Form.Item>
          <Form.Item label={bi('流量限制', 'Bandwidth Limit')} required>
            <Flex align="center" gap={12} wrap="wrap">
              <Form.Item
                name="rateKB"
                noStyle
                rules={[
                  {
                    required: true,
                    message: bi(
                      '请填写流量限制',
                      'Please enter bandwidth limit',
                    ),
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  max={1048576}
                  precision={0}
                  style={{ width: 220 }}
                />
              </Form.Item>
              <Typography.Text type="secondary">
                {bi(
                  '限制每个请求的流量上限（单位：KB，0 为不限制）',
                  'Max transfer rate per request in KB/s (0 = unlimited)',
                )}
              </Typography.Text>
            </Flex>
          </Form.Item>
        </>
      )}
      <Form.Item label=" " colon={false}>
        <Button type="primary" htmlType="submit" loading={saving}>
          {enabled ? bi('保存并启用', 'Save & Enable') : translate('ui.save_2')}
        </Button>
      </Form.Item>
    </ApplicationSettingsForm>
  );
}
