import { t as translate } from '../../i18n';
import { Button, Modal, Space, Grid } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
type Remote = {
  id: string;
  name: string;
  host: string;
  port: number;
  username: string;
};
export default function RemoteDatabases<T extends Remote>({
  label,
  rows,
  onClose,
  onAdd,
  onEdit,
  onDelete,
}: {
  label: string;
  rows: T[];
  onClose: () => void;
  onAdd: () => void;
  onEdit: (row: T) => void;
  onDelete: (row: T) => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  return (
    <Modal
      open
      title={translate('ui.remote_databases', label)}
      width={920}
      footer={null}
      onCancel={onClose}
    >
      <Button type="primary" onClick={onAdd} style={{ marginBottom: 16 }}>
        {translate('ui.add_remote_database')}
      </Button>
      <ContentSizedTable<T>
        fillColumn="host"
        rowKey="id"
        dataSource={rows}
        columns={[
          {
            title: translate('ui.server_address'),
            dataIndex: 'host',
            width: 220,
            ellipsis: true,
          },
          {
            title: translate('ui.database_port'),
            dataIndex: 'port',
            width: 110,
          },
          {
            title: translate('ui.administrator_s_name'),
            dataIndex: 'username',
            width: 160,
            ellipsis: true,
          },
          { title: translate('ui.notes'), dataIndex: 'name', width: 200 },
          {
            title: translate('ui.actions_2'),
            width: 140,
            fixed: fixedActions,
            render: (_, row) => (
              <Space>
                <Button type="link" onClick={() => onEdit(row)}>
                  {translate('ui.edit_3')}
                </Button>
                <Button type="link" danger onClick={() => onDelete(row)}>
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
