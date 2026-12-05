import { t as translate } from '../../i18n';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Form, Input, Modal, Skeleton } from 'antd';
import {
  getDockerAppStoreSource,
  saveDockerAppStoreSource,
} from '../../api/docker';
import './DockerAppStoreSourceModal.css';

type SourceFields = { url: string; publicKey: string };

export default function DockerAppStoreSourceModal({
  onClose,
  onSaved,
}: {
  onClose: () => void;
  onSaved: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<SourceFields>();
  const source = useQuery({
    queryKey: ['docker-appstore-source'],
    queryFn: getDockerAppStoreSource,
  });
  const save = useMutation({
    mutationFn: saveDockerAppStoreSource,
    onSuccess: (saved) => {
      client.setQueryData(['docker-appstore-source'], saved);
      void message.success(translate('ui.application_store_address_saved'));
      onSaved();
      onClose();
    },
  });
  const url = Form.useWatch('url', form);
  const settings = source.data;
  const custom = !!url?.trim() && url.trim() !== settings?.defaultUrl;

  return (
    <Modal
      open
      width={640}
      title={translate('ui.application_shop_settings')}
      okText={translate('ui.save_2')}
      cancelText={translate('ui.cancel_2')}
      okButtonProps={{ disabled: !settings }}
      confirmLoading={save.isPending}
      onOk={() => form.submit()}
      onCancel={() => !save.isPending && onClose()}
    >
      {source.isPending && <Skeleton active paragraph={{ rows: 2 }} />}
      {source.isError && (
        <Alert
          type="error"
          showIcon
          message={translate('ui.failed_to_read_application_store_settings')}
          action={
            <Button onClick={() => void source.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      {settings && (
        <Form
          form={form}
          className="docker-catalog-form"
          layout="horizontal"
          labelAlign="left"
          labelWrap
          colon={false}
          initialValues={{
            url: settings.url || settings.defaultUrl,
            publicKey: settings.publicKey,
          }}
          disabled={save.isPending}
          onFinish={(values: SourceFields) => save.mutate(values)}
        >
          <Form.Item
            name="url"
            label={translate('ui.application_store_api_address')}
            extra={
              custom && (
                <Button
                  type="link"
                  size="small"
                  onClick={() =>
                    form.setFieldsValue({
                      url: settings.defaultUrl,
                      publicKey: '',
                    })
                  }
                >
                  {translate('ui.restore_default_address')}
                </Button>
              )
            }
          >
            <Input placeholder={settings.defaultUrl} spellCheck={false} />
          </Form.Item>
          {custom && (
            <Form.Item
              name="publicKey"
              label={translate('ui.directory_signing_public_key')}
              extra={translate('ui.use_the_ed25519_public_key_pem_format_of')}
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: translate(
                    'ui.please_enter_the_public_key_to_sign_the',
                  ),
                },
              ]}
            >
              <Input.TextArea rows={4} spellCheck={false} />
            </Form.Item>
          )}
        </Form>
      )}
    </Modal>
  );
}
