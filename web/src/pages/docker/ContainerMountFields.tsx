import { t as translate } from '../../i18n';
import './docker-operation-form.css';
import { Button, Checkbox, Form, Input, Select, Flex } from 'antd';
import { DeleteOutlined } from '@ant-design/icons';

export default function ContainerMountFields() {
  return (
    <Form.List name="mounts">
      {(fields, { add, remove }) => (
        <Flex vertical align="start" gap={8}>
          {fields.map(({ key, name, ...rest }) => (
            <div key={key} className="docker-create-mount">
              <Form.Item {...rest} name={[name, 'type']}>
                <Select
                  aria-label={translate('ui.mount_type')}
                  options={[
                    { value: 'bind', label: translate('ui.host_directory') },
                    { value: 'volume', label: translate('ui.storage_volume') },
                  ]}
                />
              </Form.Item>
              <Form.Item
                {...rest}
                name={[name, 'source']}
                rules={[{ required: true }]}
              >
                <Input placeholder={translate('ui.host_path_volume_name')} />
              </Form.Item>
              <Form.Item
                {...rest}
                name={[name, 'target']}
                rules={[{ required: true }]}
              >
                <Input placeholder={translate('ui.container_path')} />
              </Form.Item>
              <Form.Item
                {...rest}
                name={[name, 'readOnly']}
                valuePropName="checked"
              >
                <Checkbox>{translate('ui.read_only')}</Checkbox>
              </Form.Item>
              <Button
                aria-label={translate('ui.remove_mount')}
                icon={<DeleteOutlined />}
                onClick={() => remove(name)}
              />
            </div>
          ))}
          <Button onClick={() => add({ type: 'bind', readOnly: false })}>
            {translate('ui.add_mount')}
          </Button>
        </Flex>
      )}
    </Form.List>
  );
}
