import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Space,
  Switch,
  Tag,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '../../api/client';
import type { RsyncReceiver as Receiver } from '../../api/rsync';
import RsyncReceiverEditor from './RsyncReceiverEditor';
import ContentSizedTable from '../../components/ContentSizedTable';

type Settings = {
  revision: string;
  address: string;
  port: number;
  maxConnections: number;
  timeout: number;
  dontCompress: string;
  allow: string;
  receivers: Receiver[];
};

const endpoint = '/api/software/rsync/visual';
const queryKey = ['rsync-visual'];

export default function RsyncVisual({
  running,
  busy,
  onToggle,
}: {
  running: boolean;
  busy: boolean;
  onToggle: () => void;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const config = useQuery({
    queryKey,
    queryFn: () => request<Settings>(endpoint),
  });
  const [globalOpen, setGlobalOpen] = useState(false);
  const [receiver, setReceiver] = useState<Receiver>();
  const [globalForm] = Form.useForm<Settings>();
  const save = useMutation({
    mutationFn: (data: Settings) =>
      request<Settings>(endpoint, { method: 'PUT', data }),
    onSuccess: (next) => {
      client.setQueryData(queryKey, next);
      setGlobalOpen(false);
      setReceiver(undefined);
      message.success(translate('ui.rsync_configuration_saved'));
    },
  });
  const data = config.data;
  if (config.isLoadingError)
    return <Alert type="error" message={config.error.message} />;
  if (!data) return null;
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap>
        <Button
          type="primary"
          onClick={() =>
            setReceiver({
              name: '',
              enabled: true,
              path: '/www/wwwroot',
              allow: '',
              username:
                'sync_' +
                Array.from(crypto.getRandomValues(new Uint8Array(6)), (byte) =>
                  byte.toString(16).padStart(2, '0'),
                ).join(''),
              password: Array.from(
                crypto.getRandomValues(new Uint8Array(18)),
                (byte) => byte.toString(16).padStart(2, '0'),
              ).join(''),
            })
          }
        >
          {translate('ui.create_recipient_task')}
        </Button>
        <Button onClick={() => setGlobalOpen(true)}>
          {translate('ui.global_configuration')}
        </Button>
        <Tag>
          {data.address || '0.0.0.0'}:{data.port}
        </Tag>
        <Space>
          <span>{translate('ui.reception_services')}</span>
          <Switch
            aria-label={translate('ui.reception_services')}
            checked={running}
            loading={busy}
            onChange={onToggle}
          />
        </Space>
      </Space>
      <ContentSizedTable<Receiver>
        fillColumn="path"
        rowKey="name"
        dataSource={data.receivers}
        pagination={false}
        scroll={{ x: 'max-content' }}
        columns={[
          { title: translate('ui.username'), dataIndex: 'username' },
          { title: translate('ui.receiving_directory'), dataIndex: 'path' },
          {
            title: translate('ui.ip_white_list'),
            dataIndex: 'allow',
            render: (value: string) =>
              value || translate('ui.use_global_settings'),
          },
          {
            title: translate('ui.receiving_switches_2'),
            render: (_, row) => (
              <Switch
                aria-label={translate('ui.receiving_switches', row.name)}
                checked={row.enabled}
                disabled={save.isPending}
                onChange={(enabled) =>
                  save.mutate({
                    ...data,
                    receivers: data.receivers.map((item) =>
                      item.name === row.name ? { ...item, enabled } : item,
                    ),
                  })
                }
              />
            ),
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setReceiver(row)}
                >
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.delete_receiving_job', row.username),
                      onOk: () =>
                        save.mutateAsync({
                          ...data,
                          receivers: data.receivers.filter(
                            (item) => item.name !== row.name,
                          ),
                        }),
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        title={translate('ui.rsync_global_configuration')}
        open={globalOpen}
        destroyOnHidden
        onCancel={() => setGlobalOpen(false)}
        onOk={() => globalForm.submit()}
        confirmLoading={save.isPending}
      >
        <ApplicationSettingsForm
          form={globalForm}

          preserve={false}
          initialValues={data}
          onFinish={(values) => save.mutate({ ...data, ...values })}
        >
          <Form.Item name="address" label={translate('ui.listening_address')}>
            <Input
              placeholder={translate('ui.leave_all_the_addresses_on_the_radio')}
            />
          </Form.Item>
          <Form.Item
            name="port"
            label={translate('ui.listen_port')}
            rules={[{ required: true }]}
            extra={translate(
              'ui.remote_connections_require_the_release_of_the_listening',
            )}
          >
            <InputNumber min={1} max={65535} precision={0} />
          </Form.Item>
          <Form.Item
            name="maxConnections"
            label={translate('ui.maximum_number_of_connections')}
            rules={[{ required: true }]}
            extra={translate('ui.0_unlimited')}
          >
            <InputNumber min={0} max={10000} precision={0} />
          </Form.Item>
          <Form.Item
            name="timeout"
            label={translate('ui.timeout_seconds')}
            rules={[{ required: true }]}
          >
            <InputNumber min={0} max={86400} precision={0} />
          </Form.Item>
          <Form.Item
            name="dontCompress"
            label={translate('ui.uncompressed_files')}
          >
            <Input placeholder={translate('ui.for_example_gz_zip_mp4')} />
          </Form.Item>
          <Form.Item name="allow" label={translate('ui.ip_white_list')}>
            <Input.TextArea
              rows={3}
              placeholder={translate(
                'ui.one_ip_address_or_cidr_session_per_line',
              )}
            />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
      {receiver && (
        <RsyncReceiverEditor
          key={receiver.name || 'new'}
          receiver={receiver}
          saving={save.isPending}
          onClose={() => setReceiver(undefined)}
          onSave={(row) =>
            save.mutateAsync({
              ...data,
              receivers: receiver.name
                ? data.receivers.map((item) =>
                    item.name === receiver.name ? row : item,
                  )
                : [...data.receivers, row],
            })
          }
        />
      )}
    </Space>
  );
}
