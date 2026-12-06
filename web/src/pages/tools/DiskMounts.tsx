import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  App,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tag,
  Tooltip,
} from 'antd';
import { FolderOpen } from 'lucide-react';
import { useMutation } from '@tanstack/react-query';
import { saveToolbox, type DiskDevice } from '../../api/toolbox';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatSize } from '../../utils/format';
import DirectoryPicker from '../file/DirectoryPicker';

export default function DiskMounts({
  list,
  onChanged,
}: {
  list: DiskDevice[];
  onChanged: () => Promise<unknown>;
}) {
  const { message } = App.useApp();
  const [selection, setSelection] = useState<{
    action: 'mount' | 'unmount';
    disk: DiskDevice;
  }>();
  const [directoryPicker, setDirectoryPicker] = useState(false);
  const [form] = Form.useForm<{ target: string }>();
  const change = useMutation({
    mutationFn: (data: {
      action: 'mount' | 'unmount';
      device: string;
      target: string;
    }) => saveToolbox('disks', data),
    onSuccess: async (_, data) => {
      setSelection(undefined);
      void message.success(
        data.action === 'mount'
          ? translate('ui.disk_mounted')
          : translate('ui.disk_unmounted'),
      );
      await onChanged();
    },
  });
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Button onClick={() => void onChanged()}>
        {translate('ui.refresh_2')}
      </Button>
      <ContentSizedTable<DiskDevice>
        fillColumn={['model', 'target']}
        rowKey="path"
        dataSource={list}
        size="small"
        pagination={{ defaultPageSize: 10, showSizeChanger: true }}
        columns={[
          { title: translate('ui.equipment'), dataIndex: 'path' },
          {
            title: translate('ui.model'),
            dataIndex: 'model',
            render: (value) => value || '—',
          },
          { title: translate('ui.type'), dataIndex: 'type' },
          {
            title: translate('ui.capacity'),
            dataIndex: 'size',
            render: formatSize,
          },
          {
            title: translate('ui.used'),
            dataIndex: 'used',
            render: (value?: number | null) =>
              value == null ? '—' : formatSize(value),
          },
          {
            title: translate('ui.file_system'),
            dataIndex: 'fstype',
            render: (value) => value || '—',
          },
          {
            title: translate('ui.mount_directory'),
            key: 'target',
            render: (_, row) =>
              row.mountpoints?.length
                ? row.mountpoints.map((path) => (
                    <div key={path} style={{ overflowWrap: 'anywhere' }}>
                      {path}
                    </div>
                  ))
                : '—',
          },
          {
            title: translate('ui.status_3'),
            render: (_, row) => (
              <Space>
                {row.mountpoints?.length ? (
                  <Tag color="success">{translate('ui.mounted')}</Tag>
                ) : (
                  <Tag>{translate('ui.unmounted_2')}</Tag>
                )}
                {row.system && (
                  <Tag color="blue">{translate('ui.system_disk')}</Tag>
                )}
              </Space>
            ),
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            render: (_, row) => {
              const mounted = !!row.mountpoints?.length;
              const action = mounted ? 'unmount' : 'mount';
              return (
                <Tooltip
                  title={
                    row.system
                      ? translate('ui.system_disk_protected')
                      : !mounted && !row.mountable
                        ? translate('ui.no_mounted_file_system')
                        : undefined
                  }
                >
                  <span>
                    <Button
                      type="link"
                      danger={mounted}
                      disabled={row.system || (!mounted && !row.mountable)}
                      onClick={() => {
                        setSelection({ action, disk: row });
                        form.setFieldsValue({
                          target: mounted
                            ? row.mountpoints?.[0]
                            : `/mnt/${row.path.split('/').at(-1)}`,
                        });
                      }}
                    >
                      {mounted
                        ? translate('ui.uninstall')
                        : translate('ui.mount')}
                    </Button>
                  </span>
                </Tooltip>
              );
            },
          },
        ]}
      />
      {selection && (
        <Modal
          title={`${selection.action === 'mount' ? translate('ui.mount') : translate('ui.uninstall')} ${selection.disk.path}`}
          open
          confirmLoading={change.isPending}
          onCancel={() => {
            if (!change.isPending) setSelection(undefined);
          }}
          onOk={() => form.submit()}
          okText={
            selection.action === 'mount'
              ? translate('ui.mount')
              : translate('ui.confirm_uninstall')
          }
          okButtonProps={{ danger: selection.action === 'unmount' }}
        >
          <Form
            form={form}
            layout="vertical"
            disabled={change.isPending}
            onFinish={({ target }) =>
              change.mutate({
                action: selection.action,
                device: selection.disk.path,
                target,
              })
            }
          >
            {selection.action === 'mount' ? (
              <Form.Item
                label={translate('ui.mount_directory')}
                required
                extra={translate(
                  'ui.use_an_empty_directory_this_mount_will_expire',
                )}
              >
                <Space.Compact style={{ width: '100%' }}>
                  <Form.Item
                    name="target"
                    noStyle
                    rules={[{ required: true, whitespace: true }]}
                  >
                    <Input placeholder={translate('ui.enter_absolute_path')} />
                  </Form.Item>
                  <Button
                    icon={<FolderOpen size={15} strokeWidth={1.9} />}
                    onClick={() => setDirectoryPicker(true)}
                  >
                    {translate('ui.select_directory')}
                  </Button>
                </Space.Compact>
              </Form.Item>
            ) : (
              <Form.Item
                name="target"
                label={translate('ui.uninstall_directory')}
                rules={[{ required: true }]}
              >
                <Select
                  options={selection.disk.mountpoints?.map((path) => ({
                    label: path,
                    value: path,
                  }))}
                />
              </Form.Item>
            )}
          </Form>
        </Modal>
      )}
      {directoryPicker && (
        <DirectoryPicker
          initialPath="/mnt"
          onClose={() => setDirectoryPicker(false)}
          onSelect={(target) => {
            form.setFieldValue('target', target);
            setDirectoryPicker(false);
          }}
        />
      )}
    </Space>
  );
}
