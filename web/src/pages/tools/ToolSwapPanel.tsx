import { t as translate, t } from '../../i18n';
import {
  Alert,
  Button,
  Descriptions,
  Form,
  InputNumber,
  Space,
  Typography,
  theme,
} from 'antd';
import { formatSize } from '../../utils/format';
import type { ToolboxPageState } from './index';

export default function ToolSwapPanel({
  busy,
  confirm,
  formProps,
  save,
  swap,
}: Pick<ToolboxPageState, 'busy' | 'confirm' | 'formProps' | 'save' | 'swap'>) {
  const { token } = theme.useToken();
  const savePathLabel = translate('ui.save_path').replace(/[：:]\s*$/, '');
  const entries = swap.data?.entries?.trim() ?? '';

  return (
    <>
      {swap.data && (
        <Space direction="vertical" size={16} style={{ width: '100%' }}>
          <Descriptions
            size="small"
            bordered
            column={{ xs: 1, sm: 3 }}
            items={[
              {
                key: 'total',
                label: translate('ui.total_capacity'),
                children: formatSize(swap.data.total),
              },
              {
                key: 'used',
                label: translate('ui.used'),
                children: formatSize(swap.data.used),
              },
              {
                key: 'free',
                label: translate('ui.available'),
                children: formatSize(swap.data.free),
              },
            ]}
          />
          <Form
            {...formProps}
            initialValues={{ sizeMB: swap.data.ownMB }}
            key={swap.dataUpdatedAt}
            onFinish={(v) =>
              confirm(
                t('ui.change_ezpanel_swap'),
                t('ui.set_the_ezpanel_swap_file_size_to_0'),
                () => save('swap', v),
              )
            }
          >
            <Form.Item label={savePathLabel}>
              <Typography.Text code>{swap.data.path}</Typography.Text>
            </Form.Item>
            <Form.Item
              label={translate('ui.swap_capacity')}
              name="sizeMB"
              rules={[
                {
                  required: true,
                  message: translate('ui.please_enter_a_swap_capacity'),
                },
              ]}
            >
              <InputNumber
                min={0}
                max={16384}
                precision={0}
                addonAfter="MB"
                style={{ width: 220 }}
              />
            </Form.Item>
            <Form.Item label=" " style={{ marginBottom: 0 }}>
              <Button htmlType="submit" type="primary" loading={busy}>
                {translate('ui.ok_2')}
              </Button>
            </Form.Item>
          </Form>
          <Alert
            showIcon
            type="info"
            message={`${translate('ui.save_path')}${swap.data.path}${translate('ui.sufficient_disk_space_is_required_and_sufficient_memory')}`}
          />
          {entries && (
            <pre
              style={{
                margin: 0,
                padding: '12px 14px',
                overflowX: 'auto',
                borderRadius: token.borderRadiusLG,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorFillAlter,
                fontSize: 12,
                lineHeight: 1.6,
              }}
            >
              {entries}
            </pre>
          )}
        </Space>
      )}
    </>
  );
}
