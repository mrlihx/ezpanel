import { Form, Input, Modal, Select, Switch } from 'antd';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import type { SyncthingDevice } from '../../api/syncthing';
import { t as translate } from '../../i18n';

type DeviceFormFields = Omit<SyncthingDevice, 'addresses'> & {
  addressesText: string;
};

export default function SyncthingDeviceModal({
  device,
  editing,
  saving,
  onClose,
  onSave,
}: {
  device: SyncthingDevice;
  editing: boolean;
  saving: boolean;
  onClose: () => void;
  onSave: (value: SyncthingDevice) => Promise<unknown>;
}) {
  const [form] = Form.useForm<DeviceFormFields>();

  return (
    <Modal
      open
      title={
        editing
          ? translate('ui.syncthing_edit_device')
          : translate('ui.syncthing_add_device')
      }
      width={660}
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saving}
      destroyOnHidden
      maskClosable={false}
    >
      <ApplicationSettingsForm
        form={form}
        initialValues={{
          ...device,
          addressesText: (device.addresses?.length
            ? device.addresses
            : ['dynamic']
          ).join(', '),
        }}
        autoComplete="off"
        disabled={saving}
        onFinish={async (values) => {
          const addresses = values.addressesText
            .split(/[\n,]/)
            .map((item) => item.trim())
            .filter(Boolean);
          try {
            await onSave({
              ...device,
              deviceId: values.deviceId.trim().toUpperCase(),
              name: values.name.trim(),
              addresses: addresses.length > 0 ? addresses : ['dynamic'],
              compression: values.compression,
              introducer: values.introducer,
              autoAcceptFolders: values.autoAcceptFolders,
              paused: values.paused,
            });
          } catch {
            // Error toast is handled by API client.
          }
        }}
      >
        <Form.Item
          name="deviceId"
          label={translate('ui.syncthing_remote_device_id')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input
            disabled={editing}
            placeholder="XXXXXXX-XXXXXXX-XXXXXXX-XXXXXXX-XXXXXXX-XXXXXXX-XXXXXXX-XXXXXXX"
          />
        </Form.Item>
        <Form.Item
          name="name"
          label={translate('ui.syncthing_device_name')}
          rules={[{ max: 128 }]}
        >
          <Input maxLength={128} />
        </Form.Item>
        <Form.Item
          name="addressesText"
          label={translate('ui.syncthing_device_addresses')}
          extra={translate('ui.syncthing_device_addresses_tip')}
        >
          <Input placeholder="dynamic, tcp://192.168.10.97:22000" />
        </Form.Item>
        <Form.Item
          name="compression"
          label={translate('ui.syncthing_compression')}
        >
          <Select
            options={[
              {
                value: 'metadata',
                label: translate('ui.syncthing_comp_metadata'),
              },
              {
                value: 'always',
                label: translate('ui.syncthing_comp_always'),
              },
              {
                value: 'never',
                label: translate('ui.syncthing_comp_never'),
              },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="introducer"
          label={translate('ui.syncthing_introducer')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="autoAcceptFolders"
          label={translate('ui.syncthing_auto_accept')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="paused"
          label={translate('ui.syncthing_pause')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
      </ApplicationSettingsForm>
    </Modal>
  );
}
