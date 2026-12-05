import { t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { App, Button, Flex, Form, Input, Modal, Popconfirm, Space } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  deletePluginCredential,
  pluginCredentials,
  savePluginCredential,
  type PluginCredential,
} from '../../api/plugin';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

export default function PluginCredentialSettings() {
  const client = useQueryClient();
  const { message } = App.useApp();
  const [editing, setEditing] = useState<PluginCredential | null>();
  const [form] = Form.useForm<{ name: string; value?: string }>();
  const rows = useQuery({
    queryKey: ['plugin-credentials'],
    queryFn: pluginCredentials,
  });
  const refresh = () =>
    client.invalidateQueries({ queryKey: ['plugin-credentials'] });
  const save = useMutation({
    mutationFn: (data: { name: string; value?: string }) =>
      savePluginCredential(editing?.id, data),
    onSuccess: () => {
      setEditing(undefined);
      form.resetFields();
      void refresh();
      void message.success(translate('ui.evidence_saved'));
    },
  });
  function open(row: PluginCredential | null) {
    form.resetFields();
    form.setFieldsValue({ name: row?.name, value: '' });
    setEditing(row);
  }
  return (
    <Flex vertical gap={SPACING.md}>
      <Flex justify="flex-start">
        <Button type="primary" onClick={() => open(null)}>
          {translate('ui.add_credential')}
        </Button>
      </Flex>
      <ContentSizedTable<PluginCredential>
        fillColumn="name"
        rowKey="id"
        loading={rows.isLoading}
        dataSource={rows.data}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name' },
          {
            title: translate('ui.update_time'),
            dataIndex: 'updatedAt',
            render: formatTime,
          },
          {
            title: translate('ui.actions_2'),
            key: 'action',
            render: (_, row) => (
              <Space>
                <Button type="link" onClick={() => open(row)}>
                  {translate('ui.edit_2')}
                </Button>
                <Popconfirm
                  title={translate('ui.delete_this_credential')}
                  onConfirm={async () => {
                    await deletePluginCredential(row.id);
                    await removeCachedRows(
                      client,
                      ['plugin-credentials'],
                      (item) => item.id === row.id,
                    );
                  }}
                >
                  <Button type="link" danger>
                    {translate('ui.delete_3')}
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        title={
          editing
            ? translate('ui.modification_of_evidence')
            : translate('ui.add_credential')
        }
        open={editing !== undefined}
        onCancel={() => {
          setEditing(undefined);
          form.resetFields();
        }}
        okText={translate('ui.save_2')}
        onOk={() => form.submit()}
        confirmLoading={save.isPending}
      >
        <Form
          form={form}
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          colon={false}
          onFinish={(values) => save.mutate(values)}
        >
          <Form.Item
            name="name"
            label={translate('ui.document_name')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input maxLength={64} />
          </Form.Item>
          <Form.Item
            name="value"
            label={translate('ui.content_of_the_credential')}
            rules={[{ required: editing === null }]}
          >
            <Input.Password
              autoComplete="new-password"
              maxLength={8192}
              placeholder={
                editing
                  ? translate('ui.leave_blank_to_keep_the_existing_credentials')
                  : undefined
              }
            />
          </Form.Item>
        </Form>
      </Modal>
    </Flex>
  );
}
