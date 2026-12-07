import { useState } from 'react';
import {
  App,
  Button,
  Empty,
  Flex,
  Input,
  List,
  Modal,
  Popconfirm,
  Space,
  Typography,
} from 'antd';
import { Check, Edit3, Plus, Trash2, X } from 'lucide-react';
import { t as translate } from '../../i18n';
import {
  createNodeGroup,
  deleteNodeGroup,
  updateNodeGroup,
} from '../../api/node';
import type { NodeGroup } from '../../stores/node';

export default function NodeGroupsModal({
  open,
  groups,
  onClose,
  onChanged,
}: {
  open: boolean;
  groups: NodeGroup[];
  onClose: () => void;
  onChanged: () => void;
}) {
  const { message } = App.useApp();
  const [newName, setNewName] = useState('');
  const [creating, setCreating] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);

  const handleCreate = async () => {
    const name = newName.trim();
    if (!name) return;
    setCreating(true);
    try {
      await createNodeGroup({ name, sortOrder: groups.length });
      setNewName('');
      void message.success(translate('ui.node_group_created'));
      onChanged();
    } finally {
      setCreating(false);
    }
  };

  const handleRename = async (g: NodeGroup) => {
    const name = editingName.trim();
    if (!name) return;
    setBusyId(g.id);
    try {
      await updateNodeGroup(g.id, { name, sortOrder: g.sortOrder });
      setEditingId(null);
      void message.success(translate('ui.node_group_updated'));
      onChanged();
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (id: string) => {
    setBusyId(id);
    try {
      await deleteNodeGroup(id);
      void message.success(translate('ui.node_group_deleted'));
      onChanged();
    } finally {
      setBusyId(null);
    }
  };

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={translate('ui.node_manage_groups')}
      width={480}
      footer={<Button onClick={onClose}>{translate('ui.close_2')}</Button>}
      destroyOnHidden
    >
      <Space.Compact style={{ width: '100%', marginBottom: 16 }}>
        <Input
          value={newName}
          onChange={(e) => setNewName(e.target.value)}
          placeholder={translate('ui.node_group_name_placeholder')}
          maxLength={64}
          onPressEnter={() => void handleCreate()}
        />
        <Button
          type="primary"
          icon={<Plus size={14} />}
          loading={creating}
          disabled={!newName.trim()}
          onClick={() => void handleCreate()}
        >
          {translate('ui.add')}
        </Button>
      </Space.Compact>

      {groups.length === 0 ? (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={translate('ui.node_group_empty')}
        />
      ) : (
        <List
          size="small"
          bordered
          dataSource={groups}
          renderItem={(g) => (
            <List.Item>
              {editingId === g.id ? (
                <Flex align="center" gap={8} style={{ width: '100%' }}>
                  <Input
                    size="small"
                    value={editingName}
                    onChange={(e) => setEditingName(e.target.value)}
                    maxLength={64}
                    onPressEnter={() => void handleRename(g)}
                  />
                  <Button
                    size="small"
                    type="primary"
                    icon={<Check size={13} />}
                    loading={busyId === g.id}
                    onClick={() => void handleRename(g)}
                  />
                  <Button
                    size="small"
                    icon={<X size={13} />}
                    onClick={() => setEditingId(null)}
                  />
                </Flex>
              ) : (
                <Flex
                  align="center"
                  justify="space-between"
                  style={{ width: '100%' }}
                >
                  <Typography.Text>{g.name}</Typography.Text>
                  <Space size={4}>
                    <Button
                      type="text"
                      size="small"
                      icon={<Edit3 size={14} />}
                      onClick={() => {
                        setEditingId(g.id);
                        setEditingName(g.name);
                      }}
                    />
                    <Popconfirm
                      title={translate('ui.node_group_delete_confirm')}
                      onConfirm={() => void handleDelete(g.id)}
                    >
                      <Button
                        type="text"
                        size="small"
                        danger
                        loading={busyId === g.id}
                        icon={<Trash2 size={14} />}
                      />
                    </Popconfirm>
                  </Space>
                </Flex>
              )}
            </List.Item>
          )}
        />
      )}
    </Modal>
  );
}
