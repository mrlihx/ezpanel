import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Modal,
  Select,
  Space,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { backupDatabaseTables, databaseTables } from '../../api/database';
import { formatSize } from '../../utils/format';
import { SPACING } from '../../styles/tokens';

type Props = {
  serverId: string;
  database: string;
  onClose: () => void;
  onBackedUp: () => void;
};

type FormValues = {
  tables: string[];
};

export default function TableBackupModal({
  serverId,
  database,
  onClose,
  onBackedUp,
}: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const tablesQuery = useQuery({
    queryKey: ['database-tables', serverId, database],
    queryFn: () => databaseTables(serverId, database),
  });

  const tables = tablesQuery.data?.list ?? [];

  const handleFinish = async (values: FormValues) => {
    if (!values.tables?.length) {
      setError(translate('ui.please_select_at_least_one_data_sheet'));
      return;
    }
    setSaving(true);
    setError('');
    try {
      const res = await backupDatabaseTables(serverId, database, values.tables);
      void message.success(
        translate(
          'ui.table_backup_complete',
          res.filename,
          formatSize(res.size),
        ),
      );
      onBackedUp();
      onClose();
    } catch (e) {
      setError(
        e instanceof Error ? e.message : translate('ui.form_backup_failed'),
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={translate('ui.table_backup_2', database)}
      open
      centered
      width={560}
      onCancel={() => {
        if (!saving) onClose();
      }}
      onOk={() => form.submit()}
      okText={translate('ui.start_backup')}
      confirmLoading={saving}
      closable={!saving}
      cancelButtonProps={{ disabled: saving }}
    >
      {error && (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      {tablesQuery.isError && (
        <Alert
          type="error"
          showIcon
          message={
            tablesQuery.error instanceof Error
              ? tablesQuery.error.message
              : translate('ui.failed_to_read_data_sheet')
          }
          style={{ marginBottom: SPACING.md }}
        />
      )}
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ span: 6 }}
        wrapperCol={{ span: 18 }}
        onFinish={handleFinish}
      >
        <Form.Item label={translate('ui.target_database')}>
          <Typography.Text strong>{database}</Typography.Text>
        </Form.Item>
        <Form.Item
          label={translate('ui.select_data_sheet')}
          name="tables"
          rules={[
            {
              required: true,
              message: translate('ui.please_select_at_least_one_data_sheet'),
            },
          ]}
          extra={
            <Space size={8}>
              <span>
                {translate('ui.total')}
                {tables.length}
                {translate('ui.watch')}
              </span>
              {tables.length > 0 && (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() =>
                    form.setFieldValue(
                      'tables',
                      tables.map((t) => t.name),
                    )
                  }
                >
                  {translate('ui.select_all')}
                </Button>
              )}
            </Space>
          }
        >
          <Select
            mode="multiple"
            allowClear
            showSearch
            loading={tablesQuery.isLoading}
            placeholder={translate(
              'ui.please_select_the_data_sheet_that_needs_backup',
            )}
            options={tables.map((t) => ({
              value: t.name,
              label: translate('ui.lines', t.name, t.rows, formatSize(t.size)),
            }))}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
