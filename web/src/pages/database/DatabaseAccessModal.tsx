import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Form, Input, Modal, Select } from 'antd';
import type { Database } from '../../api/database';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';

export default function DatabaseAccessModal({
  serverId,
  database,
  onClose,
  onSaved,
}: {
  serverId: string;
  database: Database;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [form] = Form.useForm();
  const [busy, setBusy] = useState(false);
  const { message } = App.useApp();
  const access = Form.useWatch('access', form);
  return (
    <Modal
      open
      title={translate('ui.set_up_database_s_competences', database.name)}
      width={LAYOUT.databaseModalWidth}
      maskClosable={false}
      confirmLoading={busy}
      cancelText={translate('ui.cancel_2')}
      okText={translate('ui.confirm_2')}
      onCancel={onClose}
      onOk={async () => {
        const values = await form.validateFields();
        setBusy(true);
        try {
          await request(
            `/api/db/servers/${serverId}/databases/${encodeURIComponent(database.name)}/access`,
            {
              method: 'PUT',
              data: {
                host:
                  values.access === 'all'
                    ? '%'
                    : values.access === 'ip'
                      ? values.ip.trim()
                      : 'localhost',
              },
            },
          );
          message.success(translate('ui.access_permissions_updated'));
          onSaved();
          onClose();
        } finally {
          setBusy(false);
        }
      }}
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={{
          access:
            database.localAccess || database.userHost === 'localhost'
              ? 'local'
              : database.userHost === '%'
                ? 'all'
                : 'ip',
          ip:
            database.localAccess ||
            database.userHost === 'localhost' ||
            database.userHost === '%'
              ? ''
              : (database.userHosts ?? [database.userHost]).join('\n'),
        }}
      >
        <Form.Item
          name="access"
          label={translate('ui.access_rights')}
          extra={translate('ui.local_servers_and_specified_ips_allow_host_and')}
        >
          <Select
            options={[
              { value: 'local', label: translate('ui.local_servers') },
              { value: 'all', label: translate('ui.all_of_them') },
              { value: 'ip', label: translate('ui.assign_ip') },
            ]}
          />
        </Form.Item>
        {access === 'ip' && (
          <Form.Item
            name="ip"
            label={translate('ui.assign_ip')}
            extra={translate('ui.one_in_each_row_supports_ipv4_ipv6_and')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate(
                  'ui.please_enter_an_ip_address_or_web_section',
                ),
              },
            ]}
          >
            <Input.TextArea
              autoSize={{ minRows: 3, maxRows: 8 }}
              placeholder={'192.168.1.10\n192.168.2.0/24'}
            />
          </Form.Item>
        )}
      </Form>
    </Modal>
  );
}
