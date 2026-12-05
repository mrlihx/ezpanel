import { t as translate } from '../../i18n';
import ContainerMountFields from './ContainerMountFields';
import {
  Alert,
  AutoComplete,
  Button,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Switch,
  type FormInstance,
} from 'antd';
import { DeleteOutlined } from '@ant-design/icons';
import type { Container, Image, Network } from '../../api/docker';
import { LAYOUT } from '../../styles/tokens';
import './docker-operation-form.css';
export type Operation = {
  kind:
    | 'container'
    | 'network'
    | 'volume'
    | 'registry'
    | 'tag'
    | 'pull'
    | 'push'
    | 'connect'
    | 'rename'
    | 'exec';
  id?: string;
  values?: Record<string, unknown>;
};
const restartOptions = [
  { value: 'no', label: translate('ui.do_not_restart_automatically') },
  {
    value: 'unless-stopped',
    label: translate('ui.always_restart_except_manual_stop'),
  },
  { value: 'always', label: translate('ui.restart_always') },
  { value: 'on-failure', label: translate('ui.unusual_exit_restart') },
];
export default function DockerOperationForm({
  operation,
  form,
  busy,
  imageList,
  networkList,
  containerList,
  registryOptions,
  onClose,
  onSubmit,
}: {
  operation?: Operation;
  form: FormInstance;
  busy: boolean;
  imageList?: Image[];
  networkList?: Network[];
  containerList?: Container[];
  registryOptions?: { value: string; label: string }[];
  onClose: () => void;
  onSubmit: () => void;
}) {
  const itemName = (row: Container) =>
    row.Names?.map((name) => name.replace(/^\//, '')).join(', ') ||
    row.Id.slice(0, 12);
  const creatingContainer = operation?.kind === 'container';
  return (
    <Modal
      open={!!operation}
      width={creatingContainer ? 800 : LAYOUT.databaseModalWidth}
      title={
        operation
          ? {
              container: translate('ui.create_container'),
              network: translate('ui.add_network'),
              volume: translate('ui.add_a_memory_scroll'),
              registry: translate('ui.repository_settings'),
              tag: translate('ui.set_image_tab'),
              pull: translate('ui.pull_the_image'),
              push: translate('ui.send_images'),
              connect: translate('ui.connect_disconnect_container'),
              rename: translate('ui.container_rename'),
              exec: translate('ui.execute_container_command'),
            }[operation.kind]
          : ''
      }
      onCancel={onClose}
      onOk={onSubmit}
      confirmLoading={busy}
      destroyOnHidden
      styles={{ body: { maxHeight: '68dvh', overflowY: 'auto' } }}
    >
      <Form
        form={form}
        className={creatingContainer ? 'docker-create-form' : undefined}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: creatingContainer ? '1 1 0' : 1 }}
        colon={false}
      >
        {['container', 'network', 'volume', 'registry', 'rename'].includes(
          operation?.kind ?? '',
        ) && (
          <Form.Item
            name="name"
            label={translate('ui.name')}
            rules={[{ required: true }]}
          >
            <Input />
          </Form.Item>
        )}
        {['container', 'pull', 'push'].includes(operation?.kind ?? '') && (
          <Form.Item
            name="image"
            label={translate('ui.image_version')}
            rules={[{ required: true }]}
          >
            <AutoComplete
              options={imageList?.flatMap((r) =>
                (r.RepoTags ?? []).map((value) => ({ value })),
              )}
              filterOption={(input, option) =>
                String(option?.value).includes(input)
              }
              placeholder={translate(
                'ui.nginx_latest_or_registry_example_com_app_1',
              )}
            />
          </Form.Item>
        )}
        {['pull', 'push'].includes(operation?.kind ?? '') && (
          <Form.Item
            name="registryId"
            label={translate('ui.warehouse_account')}
          >
            <Select options={registryOptions} />
          </Form.Item>
        )}
        {operation?.kind === 'registry' && (
          <>
            <Form.Item
              name="address"
              label={translate('ui.warehouse_address')}
              extra={translate(
                'ui.the_http_private_repository_also_needs_to_be',
              )}
              rules={[{ required: true, type: 'url' }]}
            >
              <Input placeholder="https://registry.example.com" />
            </Form.Item>
            <Form.Item name="username" label={translate('ui.username')}>
              <Input />
            </Form.Item>
            <Form.Item name="password" label={translate('ui.password')}>
              <Input.Password
                placeholder={
                  operation.id
                    ? translate('ui.leave_empty_for_original_password')
                    : ''
                }
              />
            </Form.Item>
            <Form.Item name="remark" label={translate('ui.notes')}>
              <Input.TextArea
                autoSize={{ minRows: 2, maxRows: 5 }}
                maxLength={512}
              />
            </Form.Item>
          </>
        )}
        {operation?.kind === 'network' && (
          <>
            <Form.Item name="driver" label={translate('ui.web_driven')}>
              <Select options={[{ value: 'bridge', label: 'bridge' }]} />
            </Form.Item>
            <Form.Item name="subnet" label={translate('ui.subnet')}>
              <Input placeholder={translate('ui.172_20_0_0_16_optional')} />
            </Form.Item>
            <Form.Item name="gateway" label={translate('ui.gateway')}>
              <Input placeholder={translate('ui.172_20_1_1_optional')} />
            </Form.Item>
            <Form.Item
              name="internal"
              label={translate('ui.internal_network')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        )}
        {operation?.kind === 'tag' && (
          <>
            <Form.Item
              name="repository"
              label={translate('ui.repository_image_name')}
              rules={[{ required: true }]}
            >
              <Input />
            </Form.Item>
            <Form.Item
              name="tag"
              label={translate('ui.label')}
              rules={[{ required: true }]}
            >
              <Input />
            </Form.Item>
          </>
        )}
        {operation?.kind === 'connect' && (
          <>
            <Form.Item
              name="container"
              label={translate('ui.containers_2')}
              rules={[{ required: true }]}
            >
              <Select
                options={containerList?.map((r) => ({
                  value: r.Id,
                  label: itemName(r),
                }))}
              />
            </Form.Item>
            <Form.Item name="disconnect" label={translate('ui.actions_2')}>
              <Select
                options={[
                  { value: false, label: translate('ui.connection') },
                  { value: true, label: translate('ui.disconnect') },
                ]}
              />
            </Form.Item>
          </>
        )}
        {creatingContainer && (
          <>
            <Form.Item name="restart" label={translate('ui.restart_policy')}>
              <Select options={restartOptions} />
            </Form.Item>
            <div className="docker-create-limits">
              <Form.Item name="cpus" label={translate('ui.cpu_numeric')}>
                <InputNumber
                  min={0}
                  max={1024}
                  step={0.1}
                  addonAfter={translate('ui.zero_unlimited')}
                />
              </Form.Item>
              <Form.Item
                name="memoryMB"
                label={translate('ui.memory_limit_mb')}
                labelCol={{ flex: 'none' }}
              >
                <InputNumber
                  min={0}
                  max={1048576}
                  addonAfter={translate('ui.zero_unlimited')}
                />
              </Form.Item>
            </div>
          </>
        )}
        {creatingContainer && (
          <>
            <Form.Item name="network" label={translate('ui.network_3')}>
              <Select options={networkList?.map((r) => ({ value: r.Name }))} />
            </Form.Item>
            <Form.Item
              name="env"
              label={translate('ui.environmental_variables')}
            >
              <Input.TextArea
                rows={4}
                placeholder={translate('ui.one_each_line_key_value')}
              />
            </Form.Item>
            <Form.Item
              name="command"
              label={translate('ui.start_command')}
              rules={[
                {
                  validator: (_, v) => {
                    if (!v) return Promise.resolve();
                    try {
                      const a = JSON.parse(v);
                      return Array.isArray(a) &&
                        a.every((x) => typeof x === 'string')
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error(
                              translate(
                                'ui.enter_the_arguments_as_an_array_of_strings',
                              ),
                            ),
                          );
                    } catch {
                      return Promise.reject(
                        new Error(
                          translate('ui.enter_the_arguments_as_a_json_array'),
                        ),
                      );
                    }
                  },
                },
              ]}
            >
              <Input placeholder='["nginx", "-g", "daemon off;"]' />
            </Form.Item>
            <Form.Item
              label={translate('ui.port_map')}
              className="docker-create-list"
            >
              <Form.List name="ports">
                {(fields, { add, remove }) => (
                  <Flex vertical gap={8}>
                    {fields.map(({ key, name, ...rest }) => (
                      <div key={key} className="docker-create-port">
                        <Form.Item {...rest} name={[name, 'hostIp']}>
                          <Input
                            placeholder={translate('ui.host_ip_default_all')}
                          />
                        </Form.Item>
                        <Form.Item
                          {...rest}
                          name={[name, 'host']}
                          rules={[{ required: true }]}
                        >
                          <InputNumber
                            min={1}
                            max={65535}
                            placeholder={translate('ui.host_port')}
                          />
                        </Form.Item>
                        <Form.Item
                          {...rest}
                          name={[name, 'container']}
                          rules={[{ required: true }]}
                        >
                          <InputNumber
                            min={1}
                            max={65535}
                            placeholder={translate('ui.container_port')}
                          />
                        </Form.Item>
                        <Form.Item {...rest} name={[name, 'protocol']}>
                          <Select
                            aria-label={translate('ui.agreements')}
                            options={[{ value: 'tcp' }, { value: 'udp' }]}
                          />
                        </Form.Item>
                        <Button
                          aria-label={translate('ui.remove_port_map')}
                          icon={<DeleteOutlined />}
                          onClick={() => remove(name)}
                        />
                      </div>
                    ))}
                    <div>
                      <Button
                        onClick={() => add({ protocol: 'tcp', hostIp: '' })}
                      >
                        {translate('ui.add_port')}
                      </Button>
                    </div>
                  </Flex>
                )}
              </Form.List>
            </Form.Item>
            <Form.Item
              label={translate('ui.storage_mount')}
              className="docker-create-list"
            >
              <ContainerMountFields />
            </Form.Item>
            <Form.Item
              name="autoStart"
              label={translate('ui.start_after_creation')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        )}
        {operation?.kind === 'exec' && (
          <>
            <Alert
              type="info"
              message={translate('ui.perform_one_time_orders_to_export_up_to')}
            />
            <Form.Item
              name="command"
              label={translate('ui.command_argumentsjson')}
              rules={[
                { required: true },
                {
                  validator: (_, v) => {
                    try {
                      const a = JSON.parse(v);
                      return Array.isArray(a) &&
                        a.length &&
                        a.every((x) => typeof x === 'string')
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error(
                              translate(
                                'ui.enter_the_arguments_as_an_array_of_strings',
                              ),
                            ),
                          );
                    } catch {
                      return Promise.reject(
                        new Error(translate('ui.invalid_json')),
                      );
                    }
                  },
                },
              ]}
            >
              <Input.TextArea rows={5} />
            </Form.Item>
          </>
        )}
      </Form>
    </Modal>
  );
}
