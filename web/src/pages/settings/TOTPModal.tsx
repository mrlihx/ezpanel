import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  QRCode,
  Skeleton,
  Typography,
} from 'antd';
import {
  disableTOTP,
  enableTOTP,
  setupTOTP,
  type TOTPSetup,
} from '../../api/auth';
import { SPACING } from '../../styles/tokens';
import { useNodeStore } from '../../stores/node';

export default function TOTPModal({
  mode,
  onSuccess,
  onClose,
}: {
  mode: 'enable' | 'disable';
  onSuccess: () => Promise<void> | void;
  onClose: () => void;
}) {
  const [form] = Form.useForm<{ code: string }>();
  const { message } = App.useApp();
  const [submitting, setSubmitting] = useState(false);
  const [resetting, setResetting] = useState(false);
  const [overrideSetup, setOverrideSetup] = useState<TOTPSetup>();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);

  const setupQuery = useQuery({
    queryKey: ['panel-totp-setup', activeNodeId],
    queryFn: () => setupTOTP(false),
    enabled: mode === 'enable',
    gcTime: 0,
    retry: false,
  });
  const setup = overrideSetup ?? setupQuery.data;
  const loadingSetup = setupQuery.isPending && !overrideSetup;
  const setupError = setupQuery.error
    ? setupQuery.error instanceof Error
      ? setupQuery.error.message
      : translate('ui.could_not_generate_dynamic_password_key')
    : '';

  const handleResetSecret = async () => {
    setResetting(true);
    try {
      const next = await setupTOTP(true);
      setOverrideSetup(next);
      form.resetFields();
      message.success(translate('ui.new_key_generated_re_scanning'));
    } finally {
      setResetting(false);
    }
  };

  const handleEnable = async (values: { code: string }) => {
    if (!setup) return;
    setSubmitting(true);
    try {
      await enableTOTP({ secret: setup.secret ?? '', code: values.code });
      message.success(translate('ui.two_factor_authentication_enabled'));
      await onSuccess();
      onClose();
    } finally {
      setSubmitting(false);
    }
  };

  const handleDisable = async (values: { code: string }) => {
    setSubmitting(true);
    try {
      await disableTOTP(values.code);
      message.success(translate('ui.two_factor_authentication_disabled'));
      await onSuccess();
      onClose();
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      open
      title={
        mode === 'enable'
          ? translate('ui.enable_dynamic_password_authentication')
          : translate('ui.close_dynamic_password_authentication')
      }
      width={460}
      okText={
        mode === 'enable'
          ? translate('ui.verify_and_open')
          : translate('ui.confirm_close')
      }
      okButtonProps={{
        danger: mode === 'disable',
        disabled: mode === 'enable' && !setup,
      }}
      confirmLoading={submitting}
      destroyOnHidden
      onCancel={onClose}
      onOk={() => form.submit()}
    >
      {mode === 'enable' ? (
        loadingSetup ? (
          <Skeleton active />
        ) : setupError ? (
          <Alert type="error" message={setupError} />
        ) : setup ? (
          <Flex vertical gap={SPACING.md}>
            {setup.existing ? (
              <Flex vertical gap={SPACING.sm}>
                <Alert
                  type="info"
                  showIcon
                  message={translate(
                    'ui.enter_the_current_authentication_code_of_the_certifier_2',
                  )}
                />
                <Button
                  size="small"
                  loading={resetting}
                  onClick={() => void handleResetSecret()}
                >
                  {translate('ui.change_key_binding')}
                </Button>
              </Flex>
            ) : (
              setup.otpauthUrl && (
                <Flex vertical align="center" gap={SPACING.sm}>
                  <Typography.Text type="secondary">
                    {translate('ui.use_a_dynamic_password_to_scan_the_two')}
                  </Typography.Text>
                  <div
                    style={{
                      padding: 10,
                      background: '#fff',
                      borderRadius: 10,
                      lineHeight: 0,
                    }}
                  >
                    <QRCode
                      value={setup.otpauthUrl}
                      size={168}
                      bordered={false}
                    />
                  </div>
                  <Typography.Text code copyable>
                    {setup.secret}
                  </Typography.Text>
                </Flex>
              )
            )}
          </Flex>
        ) : null
      ) : (
        <Alert
          type="warning"
          showIcon
          message={translate(
            'ui.enter_the_current_authentication_code_of_the_certifier',
          )}
        />
      )}
      {(mode === 'disable' || setup) && (
        <Form
          form={form}
          layout="vertical"
          colon={false}
          onFinish={(values) =>
            mode === 'enable'
              ? void handleEnable(values)
              : void handleDisable(values)
          }
        >
          <Form.Item
            label={translate('ui.two_factor_code')}
            name="code"
            rules={[
              {
                required: true,
                message: translate(
                  'ui.enter_6_bit_dynamic_authentication_code',
                ),
              },
              {
                pattern: /^\d{6}$/,
                message: translate(
                  'ui.please_enter_a_6_bit_digital_authentication_code',
                ),
              },
            ]}
            style={{ marginBottom: 0 }}
          >
            <Input
              size="large"
              maxLength={6}
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder={translate(
                'ui.enter_the_6_bit_number_displayed_by_the',
              )}
            />
          </Form.Item>
        </Form>
      )}
    </Modal>
  );
}
