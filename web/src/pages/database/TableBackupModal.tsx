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
      setError('请至少选择一张数据表');
      return;
    }
    setSaving(true);
    setError('');
    try {
      const res = await backupDatabaseTables(serverId, database, values.tables);
      void message.success(
        `表级备份完成：${res.filename}（${formatSize(res.size)}）`,
      );
      onBackedUp();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : '表级备份失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={`表级备份 — ${database}`}
      open
      centered
      width={560}
      onCancel={() => {
        if (!saving) onClose();
      }}
      onOk={() => form.submit()}
      okText="开始备份"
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
              : '读取数据表失败'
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
        <Form.Item label="目标数据库">
          <Typography.Text strong>{database}</Typography.Text>
        </Form.Item>
        <Form.Item
          label="选择数据表"
          name="tables"
          rules={[{ required: true, message: '请至少选择一张数据表' }]}
          extra={
            <Space size={8}>
              <span>共 {tables.length} 张表</span>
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
                  全选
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
            placeholder="请选择需要备份的数据表"
            options={tables.map((t) => ({
              value: t.name,
              label: `${t.name} (${t.rows} 行 / ${formatSize(t.size)})`,
            }))}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
