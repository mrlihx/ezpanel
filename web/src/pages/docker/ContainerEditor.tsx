import { t as translate } from '../../i18n';
import {
  Alert,
  Button,
  Checkbox,
  Collapse,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Typography,
} from 'antd';
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons';
import type { ContainerInspection } from '../../api/docker';
import ContainerMountFields from './ContainerMountFields';

export default function ContainerEditor({
  container,
  busy,
  onSubmit,
  onResource,
}: {
  container: ContainerInspection;
  busy: boolean;
  onSubmit: (data: object) => void;
  onResource: () => void;
}) {
  const [form] = Form.useForm();
  const publishAll = Form.useWatch('publishAll', form);
  const ports = Object.entries(container.HostConfig.PortBindings ?? {}).flatMap(
    ([port, bindings]) => {
      const [value, protocol] = port.split('/');
      return (bindings ?? []).map((binding) => ({
        container: Number(value),
        protocol,
        hostIp: binding.HostIp,
        host: Number(binding.HostPort),
      }));
    },
  );
  const mounts = (container.Mounts ?? [])
    .filter(
      (mount) =>
        mount.Type === 'bind' || (mount.Type === 'volume' && !!mount.Name),
    )
    .map((mount) => ({
      type: mount.Type,
      source: mount.Type === 'volume' ? mount.Name : mount.Source,
      target: mount.Destination,
      readOnly: !mount.RW,
    }));
  const inheritsMounts = !!container.HostConfig.VolumesFrom?.length;
  return (
    <Form
      form={form}
      layout="vertical"
      className="docker-container-form"
      initialValues={{
        name: container.Name.replace(/^\//, ''),
        image: container.Config.Image,
        ports,
        mounts,
        publishAll: container.HostConfig.PublishAllPorts,
        pull: false,
        env: (container.Config.Env ?? []).join('\n'),
        command: JSON.stringify(container.Config.Cmd ?? []),
      }}
      onFinish={(values) =>
        onSubmit({
          name: values.name,
          image:
            values.image.trim() === container.Config.Image && !values.pull
              ? ''
              : values.image,
          publishAll: values.publishAll,
          ports: form.isFieldsTouched(['ports', 'publishAll'])
            ? values.publishAll
              ? []
              : (values.ports ?? [])
            : undefined,
          mounts:
            !inheritsMounts &&
            JSON.stringify(values.mounts ?? []) !== JSON.stringify(mounts)
              ? (values.mounts ?? [])
              : undefined,
          pull: values.pull,
          env:
            values.env === (container.Config.Env ?? []).join('\n')
              ? undefined
              : values.env.split(/\r?\n/).filter(Boolean),
          command:
            values.command === JSON.stringify(container.Config.Cmd ?? [])
              ? undefined
              : JSON.parse(values.command),
        })
      }
    >
      <Form.Item
        name="name"
        label={translate('ui.name_of_container')}
        rules={[{ required: true, whitespace: true }]}
      >
        <Input />
      </Form.Item>
      <Form.Item
        name="image"
        label={translate('ui.image')}
        rules={[{ required: true, whitespace: true }]}
      >
        <Input />
      </Form.Item>
      <Form.Item name="pull" valuePropName="checked">
        <Checkbox>{translate('ui.save_pre_plug_images')}</Checkbox>
      </Form.Item>
      <Form.Item name="publishAll" valuePropName="checked">
        <Checkbox>
          {translate('ui.all_ports_where_image_declarations_are_published')}
        </Checkbox>
      </Form.Item>
      {!publishAll && (
        <Form.List name="ports">
          {(fields, { add, remove }) => (
            <div className="docker-port-editor">
              <div className="docker-port-row docker-port-heading">
                <span>{translate('ui.local_port')}</span>
                <span>{translate('ui.container_port')}</span>
                <span>{translate('ui.listening_address')}</span>
                <span>{translate('ui.agreements')}</span>
                <span />
              </div>
              {fields.map((field) => (
                <div className="docker-port-row" key={field.key}>
                  <Form.Item
                    name={[field.name, 'host']}
                    rules={[
                      { required: true, type: 'integer', min: 0, max: 65535 },
                    ]}
                  >
                    <InputNumber
                      aria-label={translate('ui.local_port')}
                      min={0}
                      max={65535}
                      placeholder={translate('ui.local_port')}
                    />
                  </Form.Item>
                  <Form.Item
                    name={[field.name, 'container']}
                    rules={[
                      { required: true, type: 'integer', min: 1, max: 65535 },
                    ]}
                  >
                    <InputNumber
                      aria-label={translate('ui.container_port')}
                      min={1}
                      max={65535}
                      placeholder={translate('ui.container_port')}
                    />
                  </Form.Item>
                  <Form.Item name={[field.name, 'hostIp']}>
                    <Input
                      aria-label={translate('ui.listening_ip')}
                      placeholder={translate('ui.all_addresses')}
                    />
                  </Form.Item>
                  <Form.Item
                    name={[field.name, 'protocol']}
                    rules={[{ required: true }]}
                  >
                    <Select
                      aria-label={translate('ui.agreements')}
                      options={['tcp', 'udp', 'sctp'].map((value) => ({
                        value,
                        label: value.toUpperCase(),
                      }))}
                    />
                  </Form.Item>
                  <Button
                    aria-label={translate('ui.remove_this_port')}
                    icon={<DeleteOutlined />}
                    onClick={() => remove(field.name)}
                  />
                </div>
              ))}
              <Button
                icon={<PlusOutlined />}
                onClick={() => add({ protocol: 'tcp', hostIp: '', host: 0 })}
              >
                {translate('ui.add_port')}
              </Button>
            </div>
          )}
        </Form.List>
      )}
      {['host', 'none'].includes(container.HostConfig.NetworkMode) && (
        <Alert
          type="info"
          message={translate(
            'ui.docker_handles_port_mappings_according_to_the_network',
            container.HostConfig.NetworkMode,
          )}
        />
      )}
      <Collapse
        size="small"
        items={[
          {
            key: 'advanced',
            label: translate('ui.more_settings'),
            forceRender: true,
            children: (
              <>
                <Form.Item
                  name="env"
                  label={translate('ui.environmental_variables')}
                >
                  <Input.TextArea
                    rows={4}
                    placeholder={translate('ui.one_per_row')}
                  />
                </Form.Item>
                <Form.Item
                  name="command"
                  label={translate('ui.start_command_json_parameter_array')}
                  rules={[
                    {
                      validator: (_, value: string) => {
                        try {
                          const args: unknown = JSON.parse(value);
                          if (
                            Array.isArray(args) &&
                            args.every((arg) => typeof arg === 'string')
                          )
                            return Promise.resolve();
                        } catch {
                          // 统一提示无效的 JSON 参数。
                        }
                        return Promise.reject(
                          new Error(
                            translate(
                              'ui.enter_an_array_of_strings_for_example_sh',
                            ),
                          ),
                        );
                      },
                    },
                  ]}
                >
                  <Input.TextArea rows={2} />
                </Form.Item>
                {inheritsMounts ? (
                  <Typography.Text type="secondary">
                    {translate(
                      'ui.this_container_is_mounted_from_volumesfrom_with_modifications',
                    )}
                  </Typography.Text>
                ) : (
                  <Form.Item
                    label={translate('ui.storage_mount')}
                    className="docker-create-list"
                  >
                    <ContainerMountFields />
                  </Form.Item>
                )}
                <Button onClick={onResource}>
                  {translate('ui.adjustment_of_resource_constraints')}
                </Button>
              </>
            ),
          },
        ]}
      />
      <Space style={{ marginTop: 16 }}>
        <Button type="primary" htmlType="submit" loading={busy}>
          {translate('ui.save_container_configuration')}
        </Button>
      </Space>
    </Form>
  );
}
