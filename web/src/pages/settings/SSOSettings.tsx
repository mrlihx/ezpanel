import { t as translate } from '../../i18n';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Skeleton,
  Switch,
  Typography,
} from 'antd';
import {
  saveSSOConfig,
  ssoConfig,
  type SSOConfig,
  type SSOInput,
} from '../../api/auth';
import { usePluginList } from '../../api/plugin';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';

export default function SSOSettings({
  initialEnabled,
  onSaved,
  hideSubmit,
  formId,
}: {
  initialEnabled?: boolean;
  onSaved?: (data: SSOConfig) => void;
  hideSubmit?: boolean;
  formId?: string;
} = {}) {
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const query = useQuery({
    queryKey: ['panel-sso', activeNodeId],
    queryFn: ssoConfig,
  });
  if (query.isLoadingError)
    return <Alert type="error" message={query.error.message} />;
  if (!query.data) return <Skeleton active />;
  return (
    <SSOForm
      key={`${query.dataUpdatedAt}-${String(initialEnabled)}`}
      config={query.data}
      initialEnabled={initialEnabled}
      onSaved={onSaved}
      hideSubmit={hideSubmit}
      formId={formId}
    />
  );
}

export function SSOModal({
  open,
  initialEnabled,
  onClose,
}: {
  open: boolean;
  initialEnabled?: boolean;
  onClose: () => void;
}) {
  return (
    <Modal
      open={open}
      title={translate('ui.single_sign_on_settings')}
      width={600}
      okText={translate('ui.save_2')}
      okButtonProps={{ htmlType: 'submit', form: 'panel-sso-modal-form' }}
      destroyOnHidden
      onCancel={onClose}
    >
      <SSOSettings
        initialEnabled={initialEnabled}
        hideSubmit
        formId="panel-sso-modal-form"
        onSaved={onClose}
      />
    </Modal>
  );
}

function SSOForm({
  config,
  initialEnabled,
  onSaved,
  hideSubmit,
  formId,
}: {
  config: SSOConfig;
  initialEnabled?: boolean;
  onSaved?: (data: SSOConfig) => void;
  hideSubmit?: boolean;
  formId?: string;
}) {
  const [form] = Form.useForm<SSOInput>();
  const { message } = App.useApp();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const plugins = usePluginList(true);
  const effectiveEnabled = initialEnabled ?? config.enabled;
  const enabled = Form.useWatch('enabled', form) ?? effectiveEnabled;
  const options = (plugins.data ?? []).flatMap((plugin) =>
    plugin.ssoProvider
      ? [
          {
            value: plugin.id,
            label: plugin.ssoProvider.title,
            disabled: plugin.runtimeStatus !== 'running',
          },
        ]
      : [],
  );
  const save = useMutation({
    mutationFn: saveSSOConfig,
    onSuccess: (data) => {
      client.setQueryData(['panel-sso', activeNodeId], data);
      if (activeNodeId === LOCAL_NODE_ID) {
        void client.invalidateQueries({ queryKey: ['panel-branding'] });
      }
      void message.success(translate('ui.single_sign_on_settings_saved'));
      onSaved?.(data);
    },
  });
  return (
    <Form
      id={formId}
      form={form}
      initialValues={{
        enabled: effectiveEnabled,
        pluginId: config.pluginId,
        issuer: config.issuer,
        clientId: config.clientId,
        subject: config.subject,
      }}
      labelCol={{ flex: LAYOUT.formLabelWidth }}
      wrapperCol={{ flex: 1 }}
      colon={false}
      onFinish={(values) => save.mutate(values)}
    >
      <Form.Item
        name="enabled"
        label={translate('ui.single_sign_on')}
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item
        name="pluginId"
        label={translate('ui.login_channel')}
        rules={[{ required: enabled }]}
      >
        <Select
          options={options}
          loading={plugins.isFetching}
          placeholder={translate('ui.select_enabled_oidc_plugin')}
        />
      </Form.Item>
      <Form.Item label={translate('ui.callback_address')}>
        <Typography.Text copyable>{config.callback}</Typography.Text>
      </Form.Item>
      <Form.Item
        name="issuer"
        label={translate('ui.issuer_address')}
        rules={[{ required: enabled }]}
      >
        <Input placeholder="https://identity.example.com/realm" />
      </Form.Item>
      <Form.Item
        name="clientId"
        label={translate('ui.client_id')}
        rules={[{ required: enabled }]}
      >
        <Input maxLength={256} />
      </Form.Item>
      <Form.Item
        name="clientSecret"
        label={translate('ui.client_key')}
        rules={[{ required: enabled && !config.secretSet }]}
      >
        <Input.Password
          maxLength={4096}
          autoComplete="new-password"
          placeholder={
            config.secretSet
              ? translate('ui.leave_empty_existing_key')
              : undefined
          }
        />
      </Form.Item>
      <Form.Item
        name="subject"
        label={translate('ui.account_subject')}
        rules={[{ required: enabled }]}
        style={hideSubmit ? { marginBottom: 0 } : undefined}
      >
        <Input
          maxLength={255}
          placeholder={translate('ui.sub_values_issued_by_the_identity_system')}
        />
      </Form.Item>
      {!hideSubmit && (
        <Button
          type="primary"
          htmlType="submit"
          loading={save.isPending}
          style={{ marginTop: SPACING.sm }}
        >
          {translate('ui.save_2')}
        </Button>
      )}
    </Form>
  );
}
