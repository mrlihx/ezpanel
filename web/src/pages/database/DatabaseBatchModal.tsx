import { t as translate } from '../../i18n';
import { confirmations } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Checkbox,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Typography,
} from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import type { Database } from '../../api/database';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';
import { formatSize } from '../../utils/format';

export type DatabaseBatchAction = 'access' | 'password' | 'delete';
const titles = {
  access: translate('ui.set_permissions'),
  password: translate('ui.change_password'),
  delete: translate('ui.delete_database'),
};

export default function DatabaseBatchModal({
  serverId,
  action,
  databases,
  recyclable,
  onClose,
  onStarted,
}: {
  serverId: string;
  action: DatabaseBatchAction;
  databases: Database[];
  recyclable: boolean;
  onClose: () => void;
  onStarted: (id: string) => void;
}) {
  const [form] = Form.useForm();
  const [busy, setBusy] = useState(false);
  const [permanent, setPermanent] = useState(false);
  const [verify, setVerify] = useState(false);
  const [confirmation, setConfirmation] = useState('');
  const access = Form.useWatch('access', form);
  const removePermanently = !recyclable || permanent;
  const submit = async () => {
    const values = action === 'delete' ? {} : await form.validateFields();
    setBusy(true);
    try {
      const result = await request<{ taskId: string }>(
        `/api/db/servers/${encodeURIComponent(serverId)}/databases/batch`,
        {
          method: 'POST',
          data: {
            action,
            databases: databases.map((database) => database.name),
            ...(action === 'access'
              ? {
                  host:
                    values.access === 'all'
                      ? '%'
                      : values.access === 'ip'
                        ? values.ip.trim()
                        : 'localhost',
                }
              : action === 'password'
                ? { password: values.password }
                : {
                    permanent: removePermanently,
                    confirmation:
                      confirmation === confirmations.database.label
                        ? confirmations.database.code
                        : '',
                  }),
          },
        },
      );
      onStarted(result.taskId);
      onClose();
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Modal
        open
        title={translate('ui.batch', titles[action])}
        width={
          action === 'delete'
            ? LAYOUT.trashModalWidth
            : LAYOUT.databaseModalWidth
        }
        maskClosable={false}
        confirmLoading={busy}
        okButtonProps={{ danger: action === 'delete' }}
        onCancel={onClose}
        onOk={() => {
          if (action === 'delete') {
            setConfirmation('');
            setVerify(true);
          } else void submit().catch(() => {});
        }}
      >
        <Space direction="vertical" size="large" style={{ width: '100%' }}>
          <Typography.Paragraph>
            {translate('ui.selected')}
            {databases.length}
            {translate('ui.databases')}
            {databases.map((database) => database.name).join('、')}
          </Typography.Paragraph>
          {action === 'delete' ? (
            <>
              <Alert
                type="warning"
                showIcon
                message={
                  removePermanently
                    ? translate(
                        'ui.this_deletion_cannot_be_undone_make_sure_you',
                      )
                    : translate('ui.each_database_is_backed_up_to_the_trash')
                }
              />
              <ContentSizedTable
                fillColumn="name"
                size="small"
                pagination={false}
                rowKey="name"
                scroll={{ y: 240 }}
                dataSource={databases}
                columns={[
                  { title: translate('ui.database_name_2'), dataIndex: 'name' },
                  {
                    title: translate('ui.database_size'),
                    dataIndex: 'size',
                    render: (size: number) => formatSize(size),
                  },
                  {
                    title: translate('ui.delete_result'),
                    render: () =>
                      removePermanently
                        ? translate('ui.delete_permanently')
                        : translate('ui.move_to_trash'),
                  },
                ]}
              />
              {recyclable && (
                <Checkbox
                  checked={permanent}
                  onChange={(event) => setPermanent(event.target.checked)}
                >
                  {translate('ui.permanently_delete_this_item')}
                </Checkbox>
              )}
            </>
          ) : (
            <Form
              form={form}
              layout="horizontal"
              labelCol={{ flex: LAYOUT.formLabelWidth }}
              wrapperCol={{ flex: 1 }}
              colon={false}
              initialValues={{ access: 'local' }}
              style={{ width: '100%' }}
            >
              {action === 'access' ? (
                <>
                  <Form.Item
                    name="access"
                    label={translate('ui.access_rights')}
                    extra={translate(
                      'ui.local_servers_and_specified_ips_allow_host_and',
                    )}
                  >
                    <Select
                      options={[
                        {
                          value: 'local',
                          label: translate('ui.local_servers'),
                        },
                        { value: 'all', label: translate('ui.all_of_them') },
                        { value: 'ip', label: translate('ui.assign_ip') },
                      ]}
                    />
                  </Form.Item>
                  {access === 'ip' && (
                    <Form.Item
                      name="ip"
                      label={translate('ui.assign_ip')}
                      extra={translate(
                        'ui.one_in_each_row_supports_ipv4_ipv6_and',
                      )}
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
                </>
              ) : (
                <Form.Item
                  name="password"
                  label={translate('ui.new_password')}
                  rules={[
                    {
                      required: true,
                      message: translate('ui.please_enter_a_new_password'),
                    },
                    {
                      max: 1024,
                      message: translate(
                        'ui.the_password_cannot_exceed_1024_characters',
                      ),
                    },
                  ]}
                >
                  <Input.Password autoComplete="new-password" />
                </Form.Item>
              )}
            </Form>
          )}
        </Space>
      </Modal>
      {action === 'delete' && (
        <Modal
          open={verify}
          title={translate(
            'ui.secondary_authentication_information_batch_deletion_database',
          )}
          width={LAYOUT.shellWidth}
          confirmLoading={busy}
          onCancel={() => setVerify(false)}
          okButtonProps={{
            danger: true,
            disabled: confirmation !== confirmations.database.label,
          }}
          onOk={() => void submit().catch(() => {})}
        >
          <Alert
            type="warning"
            message={translate(
              'ui.upcoming_databases',
              removePermanently
                ? translate('ui.delete_permanently')
                : translate('ui.move_to_trash'),
              databases.length,
            )}
          />
          <Typography.Paragraph style={{ marginTop: 16 }}>
            {translate('ui.type_to_confirm', confirmations.database.label)}
          </Typography.Paragraph>
          <Input
            autoFocus
            value={confirmation}
            aria-label={translate(
              'ui.enter_to_delete_database_for_second_confirmation',
            )}
            onChange={(event) => setConfirmation(event.target.value)}
          />
        </Modal>
      )}
    </>
  );
}
