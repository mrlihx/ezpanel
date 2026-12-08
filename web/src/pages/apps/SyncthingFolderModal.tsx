import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Form,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  resolveSyncthingConflict,
  saveSyncthingFolderIgnores,
  syncthingFolderConflicts,
  syncthingFolderIgnores,
  type SyncthingConflict,
  type SyncthingDevice,
  type SyncthingFolder,
} from '../../api/syncthing';
import { t as translate } from '../../i18n';
import { useNodeStore } from '../../stores/node';
import { formatSize, formatTime } from '../../utils/format';
import HostToolDirectory from './HostToolDirectory';

type FolderFormFields = Omit<SyncthingFolder, 'devices' | 'versioning'> & {
  deviceIds: string[];
  versioningType: 'none' | 'trashcan' | 'simple' | 'staggered';
};

export function SyncthingFolderModal({
  folder,
  editing,
  devices,
  saving,
  onClose,
  onSave,
}: {
  folder: SyncthingFolder;
  editing: boolean;
  devices: SyncthingDevice[];
  saving: boolean;
  onClose: () => void;
  onSave: (value: SyncthingFolder) => Promise<unknown>;
}) {
  const [form] = Form.useForm<FolderFormFields>();

  return (
    <Modal
      open
      title={
        editing
          ? translate('ui.syncthing_edit_folder')
          : translate('ui.syncthing_add_folder')
      }
      width={720}
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saving}
      destroyOnHidden
      maskClosable={false}
    >
      <ApplicationSettingsForm
        form={form}
        initialValues={{
          ...folder,
          deviceIds: folder.devices.map((d) => d.deviceId),
          versioningType: folder.versioning?.type
            ? folder.versioning.type
            : 'none',
        }}
        autoComplete="off"
        disabled={saving}
        onFinish={async (values) => {
          const nextVersioningType =
            values.versioningType === 'none' ? '' : values.versioningType;
          try {
            await onSave({
              ...folder,
              id: values.id.trim(),
              label: values.label.trim() || values.id.trim(),
              path: values.path.trim(),
              type: values.type,
              paused: folder.paused,
              rescanIntervalS: values.rescanIntervalS,
              fsWatcherEnabled: values.fsWatcherEnabled,
              fsWatcherDelayS: values.fsWatcherDelayS,
              ignorePerms: values.ignorePerms,
              maxConflicts: values.maxConflicts,
              devices: (values.deviceIds ?? []).map((deviceId) => ({
                deviceId,
              })),
              versioning: {
                type: nextVersioningType,
                params:
                  nextVersioningType &&
                  nextVersioningType === (folder.versioning?.type ?? '')
                    ? folder.versioning?.params
                    : undefined,
              },
              writePreset: !editing && Boolean(values.writePreset),
            });
          } catch {
            // Error toast is handled by API client.
          }
        }}
      >
        <Form.Item
          name="id"
          label={translate('ui.syncthing_folder_id')}
          rules={[{ required: true, whitespace: true }]}
          extra={translate('ui.syncthing_folder_id_tip')}
        >
          <Input disabled={editing} maxLength={64} placeholder="site-uploads" />
        </Form.Item>
        <Form.Item
          name="label"
          label={translate('ui.syncthing_folder_label')}
          rules={[{ max: 128 }]}
        >
          <Input maxLength={128} placeholder="Website Uploads" />
        </Form.Item>
        <Form.Item
          name="path"
          label={translate('ui.syncthing_folder_path')}
          rules={[{ required: true, whitespace: true }]}
        >
          <HostToolDirectory />
        </Form.Item>
        <Form.Item
          name="type"
          label={translate('ui.syncthing_sync_direction')}
          rules={[{ required: true }]}
        >
          <Segmented
            options={[
              {
                value: 'sendreceive',
                label: translate('ui.syncthing_type_sendreceive'),
              },
              {
                value: 'sendonly',
                label: translate('ui.syncthing_type_sendonly'),
              },
              {
                value: 'receiveonly',
                label: translate('ui.syncthing_type_receiveonly'),
              },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="deviceIds"
          label={translate('ui.syncthing_shared_devices')}
        >
          <Select
            mode="multiple"
            allowClear
            options={devices.map((dev) => ({
              value: dev.deviceId,
              label: dev.name
                ? `${dev.name} (${dev.deviceId.slice(0, 7)}...)`
                : dev.deviceId,
            }))}
          />
        </Form.Item>
        <Form.Item
          name="versioningType"
          label={translate('ui.syncthing_versioning')}
        >
          <Select
            options={[
              { value: 'none', label: translate('ui.syncthing_ver_none') },
              {
                value: 'trashcan',
                label: translate('ui.syncthing_ver_trashcan'),
              },
              {
                value: 'simple',
                label: translate('ui.syncthing_ver_simple'),
              },
              {
                value: 'staggered',
                label: translate('ui.syncthing_ver_staggered'),
              },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="fsWatcherEnabled"
          label={translate('ui.syncthing_fs_watcher')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="fsWatcherDelayS"
          label={translate('ui.syncthing_fs_watcher_delay')}
        >
          <InputNumber min={1} max={3600} precision={0} />
        </Form.Item>
        <Form.Item
          name="rescanIntervalS"
          label={translate('ui.syncthing_rescan_interval')}
        >
          <InputNumber min={10} max={86400} precision={0} />
        </Form.Item>
        <Form.Item
          name="ignorePerms"
          label={translate('ui.syncthing_ignore_perms')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="maxConflicts"
          label={translate('ui.syncthing_max_conflicts')}
        >
          <InputNumber min={-1} max={1000} precision={0} />
        </Form.Item>
        {!editing && (
          <Form.Item name="writePreset" valuePropName="checked">
            <Checkbox>{translate('ui.syncthing_write_preset_ignore')}</Checkbox>
          </Form.Item>
        )}
      </ApplicationSettingsForm>
    </Modal>
  );
}

const WEB_PRESET_IGNORES = [
  '.git',
  'node_modules',
  'vendor',
  'runtime/cache',
  '*.log',
  '*.tmp',
  '.DS_Store',
].join('\n');

export function SyncthingIgnoresModal({
  folder,
  onClose,
}: {
  folder: SyncthingFolder;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [draft, setDraft] = useState<string>();
  const query = useQuery({
    queryKey: ['syncthing-ignores', folder.id, activeNodeId],
    queryFn: ({ signal }) => syncthingFolderIgnores(folder.id, signal),
  });
  const save = useMutation({
    mutationFn: (lines: string[]) =>
      saveSyncthingFolderIgnores(folder.id, lines),
    onSuccess: () => {
      void client.invalidateQueries({
        queryKey: ['syncthing-ignores', folder.id, activeNodeId],
      });
      void message.success(translate('ui.configure_saved'));
      onClose();
    },
  });

  const text = draft ?? (query.data?.ignore ?? []).join('\n');

  return (
    <Modal
      open
      title={translate('ui.syncthing_ignores_title', folder.label || folder.id)}
      width={680}
      onCancel={onClose}
      onOk={() =>
        save.mutate(
          text
            .split('\n')
            .map((line) => line.trimEnd())
            .filter(Boolean),
        )
      }
      okButtonProps={{ disabled: query.isPending || Boolean(query.error) }}
      confirmLoading={save.isPending}
      okText={translate('ui.save_configuration')}
      destroyOnHidden
      maskClosable={false}
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Typography.Text type="secondary">
          {translate('ui.syncthing_ignores_tip')}
        </Typography.Text>
        <Button
          size="small"
          onClick={() => {
            const existing = text
              .split('\n')
              .map((l) => l.trim())
              .filter(Boolean);
            const added = WEB_PRESET_IGNORES.split('\n').filter(
              (line) => !existing.includes(line),
            );
            setDraft([...existing, ...added].join('\n'));
          }}
        >
          {translate('ui.syncthing_insert_web_preset')}
        </Button>
        {query.error && (
          <Alert type="error" message={query.error.message} showIcon />
        )}
        {query.isPending ? (
          <Skeleton active />
        ) : (
          <Input.TextArea
            rows={10}
            value={text}
            onChange={(e) => setDraft(e.target.value)}
            placeholder={WEB_PRESET_IGNORES}
            style={{ fontFamily: 'monospace' }}
          />
        )}
      </Space>
    </Modal>
  );
}

export function SyncthingConflictsModal({
  folder,
  onClose,
}: {
  folder: SyncthingFolder;
  onClose: () => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const query = useQuery({
    queryKey: ['syncthing-conflicts', folder.id, activeNodeId],
    queryFn: ({ signal }) => syncthingFolderConflicts(folder.id, signal),
  });
  const resolve = useMutation({
    mutationFn: ({
      relativePath,
      action,
    }: {
      relativePath: string;
      action: 'apply' | 'delete';
    }) => resolveSyncthingConflict(folder.id, relativePath, action),
    onSuccess: async () => {
      void message.success(translate('ui.done'));
      await query.refetch();
      await client.invalidateQueries({
        queryKey: ['syncthing-folders', activeNodeId],
      });
      await client.invalidateQueries({
        queryKey: ['syncthing-overview', activeNodeId],
      });
    },
  });

  return (
    <Modal
      open
      title={translate(
        'ui.syncthing_conflicts_title',
        folder.label || folder.id,
      )}
      width={840}
      onCancel={onClose}
      footer={<Button onClick={onClose}>{translate('ui.close_2')}</Button>}
      destroyOnHidden
    >
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          showIcon
          style={{ marginBottom: 12 }}
        />
      )}
      <ContentSizedTable<SyncthingConflict>
        rowKey="relativePath"
        fillColumn="relativePath"
        loading={query.isPending}
        dataSource={query.data?.list}
        locale={{ emptyText: translate('ui.syncthing_conflicts_empty') }}
        pagination={false}
        scroll={{ x: 'max-content' }}
        columns={[
          {
            title: translate('ui.name'),
            dataIndex: 'relativePath',
            ellipsis: true,
          },
          {
            title: translate('ui.size'),
            dataIndex: 'size',
            render: (size: number) => formatSize(size),
          },
          {
            title: translate('ui.modified'),
            dataIndex: 'modTime',
            render: (value: string) => formatTime(value),
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => {
              const rowBusy =
                resolve.isPending &&
                resolve.variables?.relativePath === row.relativePath;
              return (
                <Space>
                  <Button
                    type="link"
                    size="small"
                    disabled={rowBusy}
                    loading={rowBusy && resolve.variables?.action === 'apply'}
                    onClick={() =>
                      modal.confirm({
                        zIndex: 1100,
                        title: translate(
                          'ui.syncthing_conflict_apply_confirm',
                          row.relativePath,
                          row.originalPath,
                        ),
                        onOk: () =>
                          resolve.mutateAsync({
                            relativePath: row.relativePath,
                            action: 'apply',
                          }),
                      })
                    }
                  >
                    {translate('ui.syncthing_conflict_apply')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    danger
                    disabled={rowBusy}
                    loading={rowBusy && resolve.variables?.action === 'delete'}
                    onClick={() =>
                      modal.confirm({
                        zIndex: 1100,
                        title: `${translate('ui.syncthing_conflict_delete')}: ${row.relativePath}`,
                        okButtonProps: { danger: true },
                        onOk: () =>
                          resolve.mutateAsync({
                            relativePath: row.relativePath,
                            action: 'delete',
                          }),
                      })
                    }
                  >
                    {translate('ui.syncthing_conflict_delete')}
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />
    </Modal>
  );
}
