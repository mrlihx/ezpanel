import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { Button, Descriptions, Form, InputNumber, Typography } from 'antd';
import { formatSize } from '../../utils/format';
import type { ToolboxPageState } from './index';

export default function ToolSwapPanel({
  busy,
  confirm,
  formProps,
  save,
  swap,
}: Pick<ToolboxPageState, 'busy' | 'confirm' | 'formProps' | 'save' | 'swap'>) {
  return (
    <>
      {swap.data && (
        <>
          <Descriptions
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
              <InputNumber min={0} max={16384} precision={0} addonAfter="MB" />
            </Form.Item>
            <Form.Item label=" ">
              <Button htmlType="submit" type="primary" loading={busy}>
                {translate('ui.ok_2')}
              </Button>
            </Form.Item>
          </Form>
          <Typography.Text type="secondary">
            {translate('ui.save_path')}
            {swap.data.path}
            {translate(
              'ui.sufficient_disk_space_is_required_and_sufficient_memory',
            )}
          </Typography.Text>
          <Typography.Paragraph>
            <pre style={{ overflowX: 'auto' }}>{swap.data.entries}</pre>
          </Typography.Paragraph>
        </>
      )}
    </>
  );
}
