import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Descriptions,
  Form,
  Grid,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Skeleton,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { containerOwnership } from './containerOwnership';
import { request } from '../../api/client';
import {
  inspectContainer,
  networks,
  registries,
  type ContainerInspection,
} from '../../api/docker';
import { saveWebsite, website } from '../../api/website';
import { LAYOUT } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import ContainerEditor from './ContainerEditor';
import ContainerLogs from './ContainerLogs';
import type { Operation } from './DockerOperationForm';
import './container-manager.css';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const ContainerMonitor = lazy(() => import('./ContainerMonitor'));
const restartOptions = [
  { value: 'no', label: translate('ui.do_not_restart_automatically') },
  { value: 'on-failure', label: translate('ui.restart_on_abnormal_exit') },
  {
    value: 'unless-stopped',
    label: translate('ui.autostart_except_manual_stop'),
  },
  { value: 'always', label: translate('ui.restart_always') },
];
export const containerStates: Record<string, string> = {
  created: translate('ui.created_2'),
  running: translate('ui.running_2'),
  exited: translate('ui.stopped'),
  paused: translate('ui.paused'),
  restarting: translate('ui.restarting'),
  dead: translate('ui.abnormal_exit'),
  removing: translate('ui.deleting_2'),
};

function validTime(value?: string) {
  return value && !value.startsWith('0001-') ? formatTime(value) : '—';
}

function ContainerJSON({
  id,
  item,
}: {
  id: string;
  item: ContainerInspection;
}) {
  return (
    <div className="docker-container-code">
      <Suspense fallback={<Skeleton active />}>
        <CodeEditor
          path={`container-${id}.json`}
          editorTheme="vs-dark"
          readOnly
          value={JSON.stringify(item, null, 2)}
          options={{ wordWrap: 'on' }}
        />
      </Suspense>
    </div>
  );
}

export default function ContainerManager({
  id,
  name,
  initialTab,
  onTabChange,
  onClose,
  onNavigate,
  onChanged,
  onTask,
  onTerminal,
  onOperation,
}: {
  id: string;
  name: string;
  initialTab: string;
  onTabChange?: (tab: string) => void;
  onClose?: () => void;
  onNavigate?: () => void;
  onChanged: (name?: string) => void;
  onTask: (taskId: string) => void;
  onTerminal: () => void;
  onOperation: (operation: Operation) => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const screens = Grid.useBreakpoint();
  const [localTab, setTab] = useState(initialTab);
  const requestedTab = onTabChange ? initialTab : localTab;
  const [busy, setBusy] = useState(false);
  const [advanced, setAdvanced] = useState(false);
  const detail = useQuery({
    queryKey: ['docker-container-detail', id],
    queryFn: ({ signal }) => inspectContainer(id, signal),
    refetchInterval:
      requestedTab === 'status' || requestedTab === 'stats' ? 5000 : false,
  });
  const item = detail.data;
  const currentName = item?.Name.replace(/^\//, '') || name;
  const owner = containerOwnership(item?.Config.Labels, currentName);
  const replaceable =
    !owner && !item?.HostConfig.AutoRemove && !item?.State.Paused;
  const tab =
    ((requestedTab === 'edit' || requestedTab === 'upgrade') && !replaceable) ||
    (requestedTab === 'rename' && owner)
      ? 'status'
      : requestedTab;
  const siteId = owner?.siteId ?? '';
  const site = useQuery({
    queryKey: ['website', siteId],
    queryFn: () => website(siteId),
    enabled: Boolean(siteId) && tab === 'status',
    retry: false,
  });
  const [networkForm] = Form.useForm();
  const [proxyForm] = Form.useForm();
  const networkList = useQuery({
    queryKey: ['docker-networks'],
    queryFn: networks,
    enabled: tab === 'network',
  });
  const registryList = useQuery({
    queryKey: ['docker-registries'],
    queryFn: registries,
    enabled: tab === 'commit' || tab === 'upgrade',
  });
  const running =
    item?.State.Running &&
    !item.State.Paused &&
    item.State.Status === 'running';
  const attachments = Object.entries(item?.NetworkSettings.Networks ?? {}).map(
    ([name, value]) => ({ name, ...value }),
  );
  const ports = Object.entries(item?.NetworkSettings.Ports ?? {});
  const names = attachments.map((entry) => entry.name);
  const path = `/api/docker/containers/${id}`;
  const initialImage = item?.Config.Image ?? '';
  const registryOptions =
    registryList.data?.map((entry) => ({
      value: entry.id,
      label: entry.name,
    })) ?? [];
  const targets = [
    ...new Set(
      ports.flatMap(([key, bindings]) =>
        key.endsWith('/tcp')
          ? (bindings ?? []).flatMap(({ HostIp, HostPort }) => {
              if (!HostPort) return [];
              const host =
                !HostIp || HostIp === '0.0.0.0' || HostIp === '::'
                  ? '127.0.0.1'
                  : HostIp;
              return [
                `http://${host.includes(':') ? `[${host}]` : host}:${HostPort}`,
              ];
            })
          : [],
      ),
    ),
  ];
  async function change(job: () => Promise<unknown>, success?: string) {
    setBusy(true);
    try {
      await job();
      if (success) void message.success(success);
      await detail.refetch();
      onChanged();
    } finally {
      setBusy(false);
    }
  }
  const action = (action: string, label: string) => {
    const run = () =>
      change(
        () => request(`${path}/action`, { method: 'POST', data: { action } }),
        translate('ui.already_containers', label),
      );
    if (action === 'stop' || action === 'restart')
      modal.confirm({
        title: translate('ui.containers', label, currentName),
        onOk: run,
      });
    else void run().catch(() => {});
  };
  const enqueue = (kind: 'commit' | 'recreate', data: object) =>
    change(async () => {
      const result = await request<{ taskId: string }>(`${path}/${kind}`, {
        method: 'POST',
        data,
      });
      onTask(result.taskId);
    });
  const recreate = (data: object, upgrade = false) =>
    modal.confirm({
      title: upgrade
        ? translate('ui.upgrade_this_container')
        : translate('ui.save_container_configuration_and_reconstruction'),
      content: translate(
        'ui.the_container_in_operation_will_be_temporarily_interrupted',
      ),
      onOk: () => enqueue('recreate', data),
    });
  const host = item?.HostConfig;
  const resourceValues = {
    memoryMB: host?.Memory ? Math.ceil(host.Memory / 1048576) : undefined,
    cpus: host?.NanoCpus
      ? host.NanoCpus / 1e9
      : host?.CpuQuota && host.CpuQuota > 0
        ? host.CpuQuota / (host.CpuPeriod || 100000)
        : undefined,
    restart: host?.RestartPolicy.Name || 'no',
    retries: host?.RestartPolicy.MaximumRetryCount ?? 0,
  };
  const portLabels = (
    ports.length ? ports : Object.entries(item?.HostConfig.PortBindings ?? {})
  ).flatMap(([port, bindings]) =>
    bindings?.length
      ? bindings.map(
          ({ HostIp, HostPort }) =>
            `${HostIp ? `${HostIp}:` : ''}${HostPort} → ${port}`,
        )
      : [port],
  );
  const tags = (values: string[]) =>
    values.length ? (
      <Space size={[4, 4]} wrap>
        {values.map((value) => (
          <Tag key={value}>{value}</Tag>
        ))}
      </Space>
    ) : (
      '—'
    );
  const content = (
    <>
      {detail.error ? (
        <Alert
          showIcon
          type="error"
          message={detail.error.message}
          action={
            <Button onClick={() => void detail.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      ) : !item ? (
        <Skeleton active />
      ) : (
        <Tabs
          className="docker-container-tabs"
          tabPosition={screens.md ? 'left' : 'top'}
          activeKey={tab}
          onChange={onTabChange ?? setTab}
          destroyOnHidden
          items={[
            {
              key: 'status',
              label: translate('ui.packaging_status'),
              children: (
                <Space
                  direction="vertical"
                  size="large"
                  style={{ width: '100%' }}
                >
                  <Space wrap>
                    <Tag
                      color={
                        running
                          ? 'success'
                          : item.State.Paused
                            ? 'warning'
                            : 'default'
                      }
                    >
                      {containerStates[item.State.Status] ?? item.State.Status}
                    </Tag>
                    {item.State.Paused ? (
                      <Button
                        disabled={busy}
                        onClick={() => action('unpause', t('ui.restore_2'))}
                      >
                        {translate('ui.restore_2')}
                      </Button>
                    ) : null}
                    {item.State.Running ||
                    item.State.Status === 'restarting' ? (
                      <Button
                        disabled={busy}
                        onClick={() => action('stop', t('ui.stop'))}
                      >
                        {translate('ui.stop')}
                      </Button>
                    ) : (
                      <Button
                        type="primary"
                        disabled={busy}
                        onClick={() => action('start', t('ui.start'))}
                      >
                        {translate('ui.start')}
                      </Button>
                    )}
                    <Button
                      disabled={busy || item.State.Paused}
                      onClick={() => action('restart', t('ui.restart'))}
                    >
                      {translate('ui.restart')}
                    </Button>
                  </Space>
                  {item.State.Error && (
                    <Alert showIcon type="error" message={item.State.Error} />
                  )}
                  <Descriptions
                    bordered
                    size="small"
                    column={1}
                    items={[
                      {
                        label: translate('ui.name_of_container'),
                        children: currentName,
                      },
                      {
                        label: translate('ui.configure_attribution'),
                        children: site.data ? (
                          <Link
                            to={`/websites/${site.data.projectType}`}
                            state={{ openWebsiteSettings: site.data.id }}
                            onClick={onNavigate}
                          >
                            {site.data.name}
                          </Link>
                        ) : (
                          (owner?.label ??
                          translate('ui.independent_packagings'))
                        ),
                      },
                      {
                        label: translate('ui.container_id'),
                        children: (
                          <Typography.Text copyable={{ text: item.Id }}>
                            {item.Id.slice(0, 12)}
                          </Typography.Text>
                        ),
                      },
                      {
                        label: translate('ui.image_used'),
                        children: initialImage,
                      },
                      {
                        label: translate('ui.created'),
                        children: validTime(item.Created),
                      },
                      {
                        label: translate('ui.start_time'),
                        children: validTime(item.State.StartedAt),
                      },
                      {
                        label: translate('ui.run_time'),
                        children:
                          item.State.Running &&
                          validTime(item.State.StartedAt) !== '—'
                            ? (() => {
                                const minutes = Math.max(
                                  0,
                                  Math.floor(
                                    (detail.dataUpdatedAt -
                                      Date.parse(item.State.StartedAt)) /
                                      60000,
                                  ),
                                );
                                return minutes >= 60
                                  ? translate(
                                      'ui.hours_min',
                                      Math.floor(minutes / 60),
                                      minutes % 60,
                                    )
                                  : translate('ui.min_2', minutes);
                              })()
                            : '—',
                      },
                      {
                        label: translate('ui.port'),
                        children: tags(portLabels),
                      },
                      {
                        label: 'IPv4',
                        children: tags(
                          attachments
                            .map((entry) => entry.IPAddress)
                            .filter(Boolean),
                        ),
                      },
                      {
                        label: 'IPv6',
                        children: tags(
                          attachments
                            .map((entry) => entry.GlobalIPv6Address)
                            .filter(Boolean),
                        ),
                      },
                    ].map((entry) => ({ ...entry, key: entry.label }))}
                  />
                </Space>
              ),
            },
            {
              key: 'terminal',
              label: translate('ui.container_terminal'),
              children: (
                <Space wrap>
                  <Button
                    type="primary"
                    disabled={!running}
                    onClick={onTerminal}
                  >
                    {translate('ui.open_container_terminal')}
                  </Button>
                  <Button
                    disabled={!running}
                    onClick={() =>
                      onOperation({
                        kind: 'exec',
                        id,
                        values: { command: '["sh", "-lc", "id"]' },
                      })
                    }
                  >
                    {translate('ui.execute_command')}
                  </Button>
                  {!running && (
                    <Typography.Text type="secondary">
                      {translate(
                        'ui.only_running_containers_can_open_terminals',
                      )}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              key: 'detail',
              label: translate('ui.packaging_details'),
              children: (
                <Tabs
                  size="small"
                  destroyOnHidden
                  items={[
                    {
                      key: 'visual',
                      label: translate('ui.profile_overview'),
                      children: (
                        <Space direction="vertical" style={{ width: '100%' }}>
                          <Descriptions
                            bordered
                            size="small"
                            column={1}
                            items={[
                              {
                                label: translate('ui.image'),
                                children: initialImage || item.Image,
                              },
                              {
                                label: translate('ui.port_configuration'),
                                children: tags(portLabels),
                              },
                              {
                                label: 'CMD',
                                children: item.Config.Cmd?.join(' ') || '—',
                              },
                              {
                                label: 'ENTRYPOINT',
                                children:
                                  item.Config.Entrypoint?.join(' ') || '—',
                              },
                            ].map((entry) => ({ ...entry, key: entry.label }))}
                          />
                          <ContentSizedTable
                            fillColumn="value"
                            rowKey="index"
                            size="small"
                            pagination={false}
                            dataSource={(item.Config.Env ?? []).map(
                              (env, index) => {
                                const split = env.indexOf('=');
                                return {
                                  index,
                                  name: split < 0 ? env : env.slice(0, split),
                                  value: split < 0 ? '' : env.slice(split + 1),
                                };
                              },
                            )}
                            columns={[
                              {
                                title: translate('ui.environmental_variables'),
                                dataIndex: 'name',
                                width: 240,
                              },
                              {
                                title: translate('ui.value_2'),
                                dataIndex: 'value',
                              },
                            ]}
                          />
                        </Space>
                      ),
                    },
                    {
                      key: 'file',
                      label: translate('ui.original_json'),
                      children: <ContainerJSON id={id} item={item} />,
                    },
                  ]}
                />
              ),
            },
            {
              key: 'volumes',
              label: translate('ui.data_repository'),
              children: (
                <ContentSizedTable
                  fillColumn="Source"
                  rowKey="Destination"
                  size="small"
                  pagination={false}
                  dataSource={item.Mounts ?? []}
                  columns={[
                    {
                      title: translate('ui.data_volume_host_path'),
                      dataIndex: 'Source',
                      render: (_, row) => row.Name || row.Source,
                    },
                    {
                      title: translate('ui.packagings_directory'),
                      dataIndex: 'Destination',
                      width: 260,
                    },
                    {
                      title: translate('ui.type'),
                      dataIndex: 'Type',
                      width: 100,
                    },
                    {
                      title: translate('ui.visits'),
                      dataIndex: 'RW',
                      render: (value) =>
                        value
                          ? translate('ui.read_and_write')
                          : translate('ui.read_only'),
                    },
                  ]}
                />
              ),
            },
            {
              key: 'network',
              label: translate('ui.container_network'),
              children: (
                <Space
                  direction="vertical"
                  size="middle"
                  style={{ width: '100%' }}
                >
                  {networkList.error && (
                    <Alert type="error" message={networkList.error.message} />
                  )}
                  <Form
                    form={networkForm}
                    layout="inline"
                    onFinish={({ network }) =>
                      void change(
                        () =>
                          request(`/api/docker/networks/${network}/connect`, {
                            method: 'POST',
                            data: { container: id },
                          }),
                        t('ui.joined_network'),
                      )
                        .then(() => networkForm.resetFields())
                        .catch(() => {})
                    }
                  >
                    <Form.Item
                      name="network"
                      rules={[
                        {
                          required: true,
                          message: translate('ui.please_select_a_network'),
                        },
                      ]}
                    >
                      <Select
                        aria-label={translate('ui.select_container_network')}
                        placeholder={translate('ui.select_a_network_to_join')}
                        style={{ width: 220, maxWidth: '100%' }}
                        loading={networkList.isFetching}
                        options={networkList.data
                          ?.filter(
                            (network) =>
                              !names.includes(network.Name) &&
                              !['host', 'none'].includes(network.Name),
                          )
                          .map((network) => ({
                            value: network.Id,
                            label: network.Name,
                          }))}
                      />
                    </Form.Item>
                    <Button
                      type="primary"
                      htmlType="submit"
                      disabled={Boolean(owner) || busy}
                    >
                      {translate('ui.join_the_network')}
                    </Button>
                  </Form>
                  <ContentSizedTable
                    fillColumn="name"
                    rowKey="name"
                    size="small"
                    pagination={false}
                    dataSource={attachments}
                    columns={[
                      {
                        title: translate('ui.network_name'),
                        dataIndex: 'name',
                      },
                      {
                        title: 'IPv4',
                        dataIndex: 'IPAddress',
                        render: (value) => value || '—',
                      },
                      {
                        title: 'IPv6',
                        dataIndex: 'GlobalIPv6Address',
                        render: (value) => value || '—',
                      },
                      {
                        title: translate('ui.gateway'),
                        render: (_, row) =>
                          [row.Gateway, row.IPv6Gateway]
                            .filter(Boolean)
                            .join(' / ') || '—',
                      },
                      {
                        title: translate('ui.mac_address'),
                        dataIndex: 'MacAddress',
                        render: (value) => value || '—',
                      },
                      {
                        title: translate('ui.actions_2'),
                        render: (_, row) => (
                          <Button
                            type="link"
                            disabled={
                              Boolean(owner) ||
                              busy ||
                              ['host', 'none'].includes(row.name)
                            }
                            onClick={() =>
                              modal.confirm({
                                title: translate('ui.quit_network', row.name),
                                content: translate(
                                  'ui.the_connection_to_this_network_will_be_broken',
                                ),
                                onOk: () =>
                                  change(
                                    () =>
                                      request(
                                        `/api/docker/networks/${row.NetworkID}/connect`,
                                        {
                                          method: 'POST',
                                          data: {
                                            container: id,
                                            disconnect: true,
                                          },
                                        },
                                      ),
                                    t('ui.left_network'),
                                  ),
                              })
                            }
                          >
                            {translate('ui.leave_network')}
                          </Button>
                        ),
                      },
                    ]}
                  />
                </Space>
              ),
            },
            {
              key: 'restart',
              label: translate('ui.resources_and_restart_policy'),
              children: (
                <ApplicationSettingsForm<typeof resourceValues>
                  className="docker-container-form"
                  initialValues={resourceValues}
                  onFinish={(values) => {
                    const data = {
                      memoryMB:
                        values.memoryMB === resourceValues.memoryMB
                          ? undefined
                          : (values.memoryMB ?? undefined),
                      cpus:
                        values.cpus === resourceValues.cpus
                          ? undefined
                          : (values.cpus ?? undefined),
                      restart:
                        !host?.AutoRemove &&
                        (values.restart !== resourceValues.restart ||
                          (values.restart === 'on-failure' &&
                            values.retries !== resourceValues.retries))
                          ? values.restart
                          : undefined,
                      retries:
                        values.restart === 'on-failure' ? values.retries : 0,
                    };
                    if (
                      data.memoryMB === undefined &&
                      data.cpus === undefined &&
                      !data.restart
                    )
                      return;
                    void change(async () => {
                      const result = await request<{ Warnings?: string[] }>(
                        `${path}/update`,
                        {
                          method: 'POST',
                          data,
                        },
                      );
                      if (result.Warnings?.length)
                        void message.warning(result.Warnings.join('，'));
                      else
                        void message.success(
                          translate(
                            'ui.container_resource_limits_and_restart_policy_updated',
                          ),
                        );
                    }).catch(() => {});
                  }}
                >
                  <Form.Item
                    name="cpus"
                    label={translate('ui.cpu_limit')}
                    rules={[{ type: 'number', min: 0, max: 1024 }]}
                  >
                    <InputNumber
                      min={0}
                      max={1024}
                      step={0.1}
                      placeholder={translate('ui.leave_empty_original_value')}
                      addonAfter={translate('ui.nuclear')}
                    />
                  </Form.Item>
                  <Form.Item
                    name="memoryMB"
                    label={translate('ui.memory_limit')}
                    rules={[{ type: 'integer', min: 0, max: 1048576 }]}
                  >
                    <InputNumber
                      min={0}
                      max={1048576}
                      precision={0}
                      placeholder={translate('ui.leave_empty_original_value')}
                      addonAfter="MiB"
                    />
                  </Form.Item>
                  <Form.Item
                    name="restart"
                    label={translate('ui.restart_policy')}
                    extra={
                      host?.AutoRemove &&
                      translate(
                        'ui.automatically_deleted_containers_cannot_set_a_restart_policy',
                      )
                    }
                  >
                    <Select
                      disabled={host?.AutoRemove}
                      options={restartOptions}
                    />
                  </Form.Item>
                  <Form.Item
                    noStyle
                    shouldUpdate={(before, after) =>
                      before.restart !== after.restart
                    }
                  >
                    {({ getFieldValue }) =>
                      !host?.AutoRemove &&
                      getFieldValue('restart') === 'on-failure' && (
                        <Form.Item
                          name="retries"
                          label={translate('ui.maximum_number_of_retries')}
                          extra={translate('ui.0_indicates_unlimited_number')}
                        >
                          <InputNumber min={0} max={1000} precision={0} />
                        </Form.Item>
                      )
                    }
                  </Form.Item>
                  {owner && (
                    <Alert
                      type="info"
                      showIcon
                      message={translate(
                        'ui.this_page_is_set_for_the_current_container',
                      )}
                    />
                  )}
                  <Form.Item className="application-settings-actions">
                    <Button type="primary" htmlType="submit" loading={busy}>
                      {translate('ui.apply_thermal_update')}
                    </Button>
                  </Form.Item>
                </ApplicationSettingsForm>
              ),
            },
            {
              key: 'commit',
              label: translate('ui.create_image'),
              children: (
                <Form
                  layout="vertical"
                  className="docker-container-form"
                  initialValues={{ tag: 'latest', registry: '' }}
                  onFinish={(values) => {
                    const address = registryList.data?.find(
                      (entry) => entry.id === values.registry,
                    )?.address;
                    const registry = address
                      ?.replace(/^https?:\/\//, '')
                      .replace(/\/$/, '');
                    const name = values.name.trim();
                    const image = `${registry && !name.startsWith(`${registry}/`) ? `${registry}/` : ''}${name}:${values.tag?.trim() || 'latest'}`;
                    void enqueue('commit', {
                      image,
                      comment: values.comment,
                      author: values.author,
                      export: values.export,
                    }).catch(() => {});
                  }}
                >
                  <Form.Item label={translate('ui.create_with')}>
                    <Segmented
                      value={advanced ? 'advanced' : 'simple'}
                      onChange={(value) => setAdvanced(value === 'advanced')}
                      options={[
                        { value: 'simple', label: translate('ui.simple_mode') },
                        {
                          value: 'advanced',
                          label: translate('ui.advanced_mode'),
                        },
                      ]}
                    />
                  </Form.Item>
                  <Form.Item
                    name="name"
                    label={translate('ui.image_name')}
                    rules={[{ required: true, whitespace: true }]}
                  >
                    <Input
                      placeholder={translate('ui.for_example_my_project')}
                    />
                  </Form.Item>
                  <Form.Item name="tag" label={translate('ui.image_tabs')}>
                    <Input placeholder="latest" />
                  </Form.Item>
                  {advanced && (
                    <>
                      <Form.Item
                        name="registry"
                        label={translate('ui.warehouse_address')}
                        preserve={false}
                      >
                        <Select
                          options={[
                            { value: '', label: 'docker.io' },
                            ...registryOptions.filter(
                              (entry) => entry.value !== 'dockerhub',
                            ),
                          ]}
                        />
                      </Form.Item>
                      <Form.Item
                        name="comment"
                        label={translate('ui.description')}
                        preserve={false}
                      >
                        <Input maxLength={1024} />
                      </Form.Item>
                      <Form.Item
                        name="author"
                        label={translate('ui.author')}
                        preserve={false}
                      >
                        <Input maxLength={256} />
                      </Form.Item>
                      <Form.Item
                        name="export"
                        valuePropName="checked"
                        preserve={false}
                      >
                        <Checkbox>
                          {translate('ui.generate_and_export_after_tar_gz')}
                        </Checkbox>
                      </Form.Item>
                    </>
                  )}
                  <Button type="primary" htmlType="submit" loading={busy}>
                    {translate('ui.generate_images')}
                  </Button>
                </Form>
              ),
            },
            ...(replaceable
              ? [
                  {
                    key: 'edit',
                    label: translate('ui.edit_containers'),
                    children: (
                      <ContainerEditor
                        container={item}
                        busy={busy}
                        onResource={() => setTab('restart')}
                        onSubmit={recreate}
                      />
                    ),
                  },
                  {
                    key: 'upgrade',
                    label: translate('ui.upgrade_containers'),
                    children: (
                      <Form
                        layout="vertical"
                        className="docker-container-form"
                        initialValues={{ image: initialImage, pull: true }}
                        onFinish={(values) =>
                          recreate({ ...values, upgrade: true }, true)
                        }
                      >
                        <Form.Item label={translate('ui.current_image')}>
                          <Typography.Text>{initialImage}</Typography.Text>
                        </Form.Item>
                        <Form.Item
                          name="image"
                          label={translate('ui.target_image')}
                          rules={[{ required: true, whitespace: true }]}
                        >
                          <Input
                            placeholder={translate('ui.image_name_tab_2')}
                          />
                        </Form.Item>
                        <Form.Item
                          name="registryId"
                          label={translate('ui.warehouse_evidence')}
                        >
                          <Select
                            allowClear
                            placeholder={translate(
                              'ui.no_authentication_required',
                            )}
                            options={registryOptions}
                          />
                        </Form.Item>
                        <Form.Item name="pull" valuePropName="checked">
                          <Checkbox>
                            {translate('ui.pull_the_target_image')}
                          </Checkbox>
                        </Form.Item>
                        <Form.Item name="force" valuePropName="checked">
                          <Checkbox>
                            {translate(
                              'ui.rebuild_the_container_when_the_image_is_the',
                            )}
                          </Checkbox>
                        </Form.Item>
                        <Button type="primary" htmlType="submit" loading={busy}>
                          {translate('ui.upgrade_containers')}
                        </Button>
                      </Form>
                    ),
                  },
                ]
              : []),
            ...(!owner
              ? [
                  {
                    key: 'rename',
                    label: translate('ui.rename'),
                    children: (
                      <Form
                        key={currentName}
                        layout="vertical"
                        className="docker-container-form"
                        initialValues={{ name: currentName }}
                        onFinish={({ name }) =>
                          void change(async () => {
                            await request(`${path}/action`, {
                              method: 'POST',
                              data: { action: 'rename', name: name.trim() },
                            });
                            onChanged(name.trim());
                          }, t('ui.container_renamed')).catch(() => {})
                        }
                      >
                        <Form.Item
                          name="name"
                          label={translate('ui.name_of_container')}
                          rules={[{ required: true, whitespace: true }]}
                        >
                          <Input />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" loading={busy}>
                          {translate('ui.save_name')}
                        </Button>
                      </Form>
                    ),
                  },
                ]
              : []),
            {
              key: 'stats',
              label: translate('ui.real_time_monitoring'),
              children: (
                <Suspense fallback={<Skeleton active />}>
                  <ContainerMonitor
                    id={id}
                    active={!!running && tab === 'stats'}
                  />
                </Suspense>
              ),
            },
            {
              key: 'logs',
              label: translate('ui.container_log'),
              children: <ContainerLogs id={id} name={currentName} />,
            },
            {
              key: 'proxy',
              label: translate('ui.reverse_proxy'),
              children: (
                <Form
                  form={proxyForm}
                  layout="vertical"
                  className="docker-container-form"
                  initialValues={{ target: targets[0] }}
                  onFinish={(values) =>
                    void change(async () => {
                      const site = await saveWebsite(undefined, {
                        name: '',
                        type: 'proxy',
                        projectType: 'proxy',
                        root: '',
                        remark: '',
                        phpVersion: '',
                        domains: values.domains
                          .split(/\r?\n/)
                          .map((entry: string) => entry.trim())
                          .filter(Boolean),
                        proxyRoutes: [
                          {
                            name: currentName,
                            path: '/',
                            target: values.target,
                            host: '',
                            enabled: true,
                          },
                        ],
                      });
                      proxyForm.setFieldValue('domains', '');
                      void client.invalidateQueries({ queryKey: ['websites'] });
                      void message.success(
                        translate('ui.reverse_proxy_created', site.name),
                      );
                    }).catch(() => {})
                  }
                >
                  <Form.Item
                    name="domains"
                    label={translate('ui.access_domain_name_or_ip')}
                    rules={[{ required: true, whitespace: true }]}
                  >
                    <Input.TextArea
                      rows={2}
                      placeholder={translate('ui.one_in_each_row_specify_port')}
                    />
                  </Form.Item>
                  <Form.Item
                    name="target"
                    label={translate('ui.proxy_targets')}
                    rules={[{ required: true }]}
                    extra={
                      targets.length
                        ? undefined
                        : translate('ui.the_container_can_be_used_as_a_proxy')
                    }
                  >
                    <Select
                      placeholder={translate('ui.select_the_released_tcp_port')}
                      options={targets.map((value) => ({
                        label: value,
                        value,
                      }))}
                    />
                  </Form.Item>
                  <Space wrap>
                    <Button
                      type="primary"
                      htmlType="submit"
                      loading={busy}
                      disabled={!targets.length}
                    >
                      {translate('ui.create_reverse_proxy')}
                    </Button>
                    <Link to="/websites/proxy" onClick={onNavigate}>
                      {translate('ui.manage_reverse_proxy_sites')}
                    </Link>
                  </Space>
                </Form>
              ),
            },
          ]}
        />
      )}
    </>
  );
  return (
    <Modal
      open
      title={translate('ui.containers_3', currentName)}
      width={LAYOUT.toolboxWidth}
      className={tab === 'logs' ? 'docker-container-log-modal' : undefined}
      centered
      footer={null}
      maskClosable={false}
      onCancel={onClose}
      styles={{ body: { height: '72dvh', display: 'flex', minWidth: 0 } }}
    >
      {content}
    </Modal>
  );
}
