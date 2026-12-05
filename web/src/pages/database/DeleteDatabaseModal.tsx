import { t as translate } from '../../i18n';
import { confirmations } from '../../i18n';
import { useState } from 'react';
import { Alert, Checkbox, Input, Modal, Space, Typography } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';
import { formatSize, formatTime } from '../../utils/format';

export default function DeleteDatabaseModal({
  name,
  url,
  recyclable,
  size,
  location,
  createdAt,
  onClose,
  onDeleted,
}: {
  name: string;
  url: string;
  recyclable: boolean;
  size?: number;
  location?: string;
  createdAt?: string;
  onClose: () => void;
  onDeleted: (result: { taskId?: string }) => void;
}) {
  const [confirmation, setConfirmation] = useState(''),
    [verify, setVerify] = useState(false),
    [permanent, setPermanent] = useState(false),
    [busy, setBusy] = useState(false);
  const removePermanently = !recyclable || permanent;
  return (
    <>
      <Modal
        open
        title={translate('ui.delete_database')}
        width={LAYOUT.trashModalWidth}
        onCancel={onClose}
        okText={translate('ui.ok_2')}
        okButtonProps={{ danger: true }}
        onOk={() => {
          setConfirmation('');
          setVerify(true);
        }}
      >
        <Space direction="vertical" size="large" style={{ width: '100%' }}>
          <Alert
            showIcon
            type="warning"
            message={translate('ui.warning')}
            description={
              removePermanently
                ? translate(
                    'ui.deleting_the_database_permanently_removes_all_of_its',
                  )
                : translate(
                    'ui.the_database_account_number_and_permission_to_keep',
                  )
            }
          />
          <ContentSizedTable
            fillColumn="name"
            size="small"
            pagination={false}
            rowKey="name"
            dataSource={[{ name, size, location, createdAt }]}
            columns={[
              { title: translate('ui.database_name_2'), dataIndex: 'name' },
              {
                title: translate('ui.database_size'),
                dataIndex: 'size',
                render: (value) => (value == null ? '—' : formatSize(value)),
              },
              {
                title: translate('ui.database_location'),
                dataIndex: 'location',
                render: (value) => value || '—',
              },
              {
                title: translate('ui.created'),
                dataIndex: 'createdAt',
                render: (value) => (value ? formatTime(value) : '—'),
              },
              {
                title: translate('ui.delete_result'),
                render: () => (
                  <Typography.Text
                    type={removePermanently ? 'danger' : undefined}
                  >
                    {removePermanently
                      ? translate('ui.delete_permanently')
                      : translate('ui.move_to_trash')}
                  </Typography.Text>
                ),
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
          <Typography.Paragraph type="danger">
            {translate(
              'ui.please_check_carefully_the_above_deleted_information_to',
            )}
            {!recyclable && translate('ui.deleting_this_database_is_permanent')}
          </Typography.Paragraph>
        </Space>
      </Modal>
      <Modal
        open={verify}
        title={translate(
          'ui.secondary_authentication_of_information_delete_database',
        )}
        width={LAYOUT.shellWidth}
        onCancel={() => setVerify(false)}
        confirmLoading={busy}
        okText={translate('ui.ok_2')}
        okButtonProps={{
          danger: true,
          disabled: confirmation !== confirmations.database.label,
        }}
        onOk={async () => {
          setBusy(true);
          try {
            const result = await request<{ taskId?: string } | null>(url, {
              method: 'DELETE',
              data: {
                confirmName: name,
                confirmation:
                  confirmation === confirmations.database.label
                    ? confirmations.database.code
                    : '',
                ...(url.includes('/nosql/')
                  ? {}
                  : { permanent: removePermanently }),
              },
            });
            onDeleted(result || {});
            onClose();
          } finally {
            setBusy(false);
          }
        }}
      >
        <Space direction="vertical" size="large" style={{ width: '100%' }}>
          <Alert
            type="warning"
            showIcon
            message={translate(
              'ui.upcoming_database',
              removePermanently
                ? translate('ui.delete_permanently')
                : translate('ui.move_to_trash'),
              name,
            )}
            description={
              removePermanently
                ? translate('ui.this_deletion_cannot_be_undone_make_sure_you')
                : translate(
                    'ui.the_panel_backs_up_the_database_before_deleting',
                  )
            }
          />
          <div>
            <Typography.Paragraph>
              {translate('ui.please_enter_manually')}{' '}
              <Typography.Text type="danger">
                {confirmations.database.label}
              </Typography.Text>
              {translate('ui.validation_2')}
            </Typography.Paragraph>
            <Input
              autoFocus
              value={confirmation}
              aria-label={translate(
                'ui.enter_to_delete_database_for_second_confirmation',
              )}
              onChange={(event) => setConfirmation(event.target.value)}
            />
          </div>
        </Space>
      </Modal>
    </>
  );
}
