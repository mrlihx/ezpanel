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
      void message.success('应用商店地址已保存');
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
      title="应用商店设置"
      okText="保存"
      cancelText="取消"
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
          message="读取应用商店设置失败"
          action={<Button onClick={() => void source.refetch()}>重试</Button>}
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
            label="应用商店 API 地址"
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
                  恢复默认地址
                </Button>
              )
            }
          >
            <Input placeholder={settings.defaultUrl} spellCheck={false} />
          </Form.Item>
          {custom && (
            <Form.Item
              name="publicKey"
              label="目录签名公钥"
              extra="使用目录发布方的 Ed25519 公钥（PEM 格式）。"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: '请输入目录签名公钥',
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
