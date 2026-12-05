import { t as translate } from '../../i18n';
import { useNavigate } from 'react-router-dom';
import { useState, useEffect, useMemo, useRef } from 'react';
import {
  Alert,
  App,
  Flex,
  Form,
  Grid,
  Input,
  Radio,
  theme,
  type MenuProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useParams, useSearchParams } from 'react-router-dom';
import { request } from '../../api/client';
import { applicationGuard } from '../../api/software';
import {
  containers,
  dockerOverview,
  images,
  networks,
  volumes,
  registries,
  searchImages,
  pullImage,
  pushImage,
  type Container,
} from '../../api/docker';
import { type Operation } from './DockerOperationForm';
import { listTasks } from '../../api/task';
import { formatSize } from '../../utils/format';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import { useSectionRefresh } from '../../hooks/useSectionRefresh';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { containerOwnership } from './containerOwnership';
export default function useDockerPage() {
  const navigate = useNavigate();
  const fixedActions = Grid.useBreakpoint().lg ? ('right' as const) : undefined;
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const { token } = theme.useToken();
  const [imageTask, setImageTask] = useState<'load' | 'build'>();
  const [params] = useSearchParams();
  const { section, view, resource, detailTab } = useParams();
  const legacy = params.get('tab');
  const legacyImage = legacy === 'online' ? 'search' : params.get('image');
  const route = useRoutedTab(
    'docker',
    '/docker',
    section,
    [
      'overview',
      'appstore',
      'containers',
      'images',
      'networks',
      'volumes',
      'registries',
      'compose',
      'settings',
    ],
    {
      keys: !section ? ['tab', 'image'] : ['tab'],
      tab: legacy === 'online' ? 'images' : legacy,
      suffix:
        (legacy === 'images' || legacy === 'online') &&
        legacyImage &&
        ['local', 'search'].includes(legacyImage)
          ? `/${legacyImage}`
          : undefined,
    },
  );
  const tab = route.tab;
  const imageRoute = useRoutedTab(
    'dockerImages',
    '/docker/images',
    section === 'images' ? view : undefined,
    ['local', 'search'],
    { keys: ['image'], tab: params.get('image') },
    section !== 'images' || route.loading,
  );
  const imageView = imageRoute.tab;
  const settingsRoute = useRoutedTab(
    'dockerSettings',
    '/docker/settings',
    section === 'settings' ? view : undefined,
    ['basic', 'full'],
    undefined,
    section !== 'settings' || route.loading,
  );
  const [keyword, setKeyword] = useState('');
  const [terminal, setTerminal] = useState<string>();
  const [term, setTerm] = useState('');
  const [selected, setSelected] = useState<React.Key[]>([]);
  const [busy, setBusy] = useState(false);
  const [operation, setOperation] = useState<Operation>();
  const [form] = Form.useForm();
  const [task, setTask] = useState<string>();
  const [detail, setDetail] = useState<{
    id: string;
    name: string;
    tab: string;
  }>();
  const [jsonDetail, setJsonDetail] = useState<{
    title: string;
    content: unknown;
  }>();
  const overview = useQuery({
    queryKey: ['docker-overview'],
    queryFn: dockerOverview,
  });
  useSectionRefresh(tab, tab === 'overview' ? overview.refetch : undefined);
  const online = !!overview.data?.running;
  const tasks = useQuery({
    queryKey: ['docker-tasks'],
    queryFn: ({ signal }) =>
      listTasks({ module: 'docker', status: 'running' }, signal),
    enabled: online,
    refetchInterval: (query) =>
      !query.state.error && (query.state.data?.total ?? 0) > 0 ? 3000 : false,
  });
  const containerList = useQuery({
    queryKey: ['docker-containers'],
    queryFn: containers,
    enabled:
      online &&
      (tab === 'containers' ||
        (tab === 'images' && imageView === 'local') ||
        tab === 'volumes' ||
        operation?.kind === 'connect'),
    refetchInterval: (query) =>
      !query.state.error && tab === 'containers' ? 15000 : false,
  });
  const imageList = useQuery({
    queryKey: ['docker-images'],
    queryFn: images,
    enabled:
      online &&
      (tab === 'containers' ||
        (tab === 'images' && imageView === 'local') ||
        operation?.kind === 'container'),
  });
  const tagsByImage = useMemo(
    () => new Map(imageList.data?.map((image) => [image.Id, image.RepoTags])),
    [imageList.data],
  );
  const containersByImage = useMemo(() => {
    const rows = new Map<string, Container[]>();
    for (const container of containerList.data ?? []) {
      const matches = rows.get(container.ImageID);
      if (matches) matches.push(container);
      else rows.set(container.ImageID, [container]);
    }
    return rows;
  }, [containerList.data]);
  const containerImageName = (container: Container) => {
    const [reference] = container.Image.split('@');
    const imageID = container.ImageID.replace(/^sha256:/, '');
    const hasName =
      reference &&
      !reference.startsWith('sha256:') &&
      !(imageID.startsWith(reference) && /^[a-f0-9]+$/.test(reference));
    const tags = tagsByImage.get(container.ImageID);
    if (hasName) {
      if (reference.lastIndexOf(':') > reference.lastIndexOf('/'))
        return reference;
      return (
        tags?.find((tag) => tag === `${reference}:latest`) ||
        tags?.find((tag) => tag.startsWith(`${reference}:`)) ||
        reference
      );
    }
    return (
      tags?.[0] ||
      (imageList.isPending
        ? translate('ui.reading_4')
        : imageList.isError
          ? translate('ui.could_not_read')
          : translate('ui.untagged_image'))
    );
  };
  const networkList = useQuery({
    queryKey: ['docker-networks'],
    queryFn: networks,
    enabled:
      online &&
      (tab === 'networks' ||
        tab === 'overview' ||
        operation?.kind === 'container'),
  });
  const volumeList = useQuery({
    queryKey: ['docker-volumes'],
    queryFn: volumes,
    enabled: online && tab === 'volumes',
  });
  const registryList = useQuery({
    queryKey: ['docker-registries'],
    queryFn: registries,
    enabled:
      tab === 'registries' ||
      operation?.kind === 'pull' ||
      operation?.kind === 'push',
  });
  const search = useQuery({
    queryKey: ['docker-search', term],
    queryFn: () => searchImages(term),
    enabled: online && tab === 'images' && imageView === 'search' && !!term,
  });
  const guard = useQuery({
    queryKey: ['app-guard', 'docker'],
    queryFn: () => applicationGuard('docker'),
    enabled: tab === 'settings' && !!overview.data?.installed,
  });
  const refresh = () => {
    for (const queryKey of [
      ['docker-overview'],
      ['docker-containers'],
      ['docker-images'],
      ['docker-networks'],
      ['docker-volumes'],
      ['docker-registries'],
      ['docker-container-detail'],
      ['docker-tasks'],
      ['compose-projects'],
      ['compose-project-detail'],
      ['compose-project-logs'],
      ['compose-project-revisions'],
      ['docker-appstore'],
      ['app-guard', 'docker'],
    ])
      void client.invalidateQueries({ queryKey });
  };
  const run = async (job: () => Promise<unknown>, reload = true) => {
    setBusy(true);
    try {
      await job();
    } finally {
      if (reload) refresh();
      setBusy(false);
    }
  };
  const open = (next: Operation) => {
    form.resetFields();
    form.setFieldsValue({
      autoStart: true,
      restart: 'unless-stopped',
      memoryMB: 0,
      cpus: 0,
      network: 'bridge',
      driver: 'bridge',
      disconnect: false,
      registryId: 'dockerhub',
      tag: 'latest',
      ports: [],
      mounts: [],
      ...next.values,
    });
    setOperation(next);
  };
  const filter = (
    <Input.Search
      placeholder={translate('ui.search_for_name_or_id')}
      allowClear
      style={{ width: 280, maxWidth: '100%' }}
      value={keyword}
      onChange={(event) => setKeyword(event.target.value)}
    />
  );
  const match = (text: string) =>
    text.toLowerCase().includes(keyword.toLowerCase());
  const destroy = (
    kind: string,
    id: string,
    name: string,
    owner?: ReturnType<typeof containerOwnership>,
  ) => {
    const appStoreOnly =
      owner && 'deleteFromAppStore' in owner && owner.deleteFromAppStore;
    const dialog = modal.confirm({
      title: translate('ui.delete_7', name),
      content: owner ? (
        <Alert
          type={'deleteFromAppStore' in owner ? 'error' : 'warning'}
          showIcon
          message={
            appStoreOnly
              ? translate(
                  'ui.please_check_the_database_and_unload_the_instance',
                )
              : owner.removal
          }
          description={
            owner.link && (
              <a
                href={owner.link}
                onClick={(event) => {
                  event.preventDefault();
                  dialog.destroy();
                  void navigate(owner.link!);
                }}
              >
                {owner.action}
              </a>
            )
          }
        />
      ) : kind === 'containers' ? (
        translate('ui.the_container_will_be_deleted_and_the_mounted')
      ) : (
        translate('ui.this_operation_is_irrevocable_and_the_resource_in')
      ),
      okText: owner ? translate('ui.delete_still') : translate('ui.delete_3'),
      okButtonProps: {
        danger: true,
        style: appStoreOnly ? { display: 'none' } : undefined,
      },
      onOk: () =>
        run(async () => {
          await request(`/api/docker/${kind}/${encodeURIComponent(id)}`, {
            method: 'DELETE',
          });
          if (kind === 'volumes') {
            await client.cancelQueries({ queryKey: ['docker-volumes'] });
            client.setQueryData<Awaited<ReturnType<typeof volumes>>>(
              ['docker-volumes'],
              (data) =>
                data && {
                  ...data,
                  Volumes:
                    data.Volumes?.filter((row) => row.Name !== id) ?? null,
                },
            );
          } else if (kind === 'registries') {
            await removeCachedRows(
              client,
              ['docker-registries'],
              (row) => row.id === id,
            );
          } else {
            await removeCachedRows<{ Id: string }>(
              client,
              ['docker-' + kind],
              (row) => row.Id === id,
            );
          }
          setSelected((keys) => keys.filter((key) => key !== id));
          void client.invalidateQueries({
            queryKey: ['docker-overview'],
            refetchType: 'none',
          });
        }, false),
    });
  };
  const prune = (kind: string) => {
    let scope: 'dangling' | 'unused' = 'dangling';
    modal.confirm({
      title:
        kind === 'images'
          ? translate('ui.clear_image')
          : translate('ui.cleaning_up_unused_resources'),
      content:
        kind === 'images' ? (
          <Flex vertical gap={12}>
            <Radio.Group
              defaultValue={scope}
              onChange={(event) => {
                scope = event.target.value;
              }}
            >
              <Flex vertical gap={8}>
                <Radio value="dangling">
                  {translate('ui.clearing_only_the_suspension_images')}
                  <span
                    style={{
                      display: 'block',
                      color: token.colorTextSecondary,
                    }}
                  >
                    {translate(
                      'ui.clears_images_that_are_not_labelled_and_are',
                    )}
                  </span>
                </Radio>
                <Radio value="unused">
                  {translate('ui.clear_images_not_quoted_in_containers')}
                  <span
                    style={{
                      display: 'block',
                      color: token.colorTextSecondary,
                    }}
                  >
                    {translate(
                      'ui.includes_a_picture_with_a_label_return_images',
                    )}
                  </span>
                </Radio>
              </Flex>
            </Radio.Group>
            <span>
              {translate('ui.the_images_quoted_in_the_running_and_stopped')}
            </span>
          </Flex>
        ) : kind === 'volumes' ? (
          translate('ui.storage_volumes_and_data_not_quoted_in_containers')
        ) : kind === 'containers' ? (
          translate('ui.only_separate_containers_that_have_been_stopped_are')
        ) : (
          translate('ui.only_docker_determines_unused_resources_to_be_cleared')
        ),
      okText: kind === 'images' ? translate('ui.cleanup') : undefined,
      okButtonProps: { danger: true },
      onOk: () =>
        run(async () => {
          const result = await request(`/api/docker/prune/${kind}`, {
            method: 'POST',
            params: kind === 'images' ? { scope } : undefined,
          });
          setJsonDetail({
            title: translate('ui.cleanup_results'),
            content: result,
          });
        }),
    });
  };
  async function transfer(
    kind: 'pull' | 'push',
    image: string,
    registryId?: string,
  ) {
    const result = await (kind === 'pull'
      ? pullImage(image, registryId)
      : pushImage(image, registryId));
    setTask(result.taskId);
    void client.invalidateQueries({ queryKey: ['docker-tasks'] });
  }
  async function action(row: Container, name: string) {
    await run(() =>
      request(`/api/docker/containers/${row.Id}/action`, {
        method: 'POST',
        data: { action: name },
      }),
    );
  }
  const itemName = (row: Container) =>
    row.Names?.map((name) => name.replace(/^\//, '')).join(', ') ||
    row.Id.slice(0, 12);
  const actions = (row: Container): MenuProps['items'] => [
    ...(!['running', 'paused', 'restarting'].includes(row.State)
      ? [{ key: 'start', label: translate('ui.start') }]
      : []),
    ...(['running', 'paused', 'restarting'].includes(row.State)
      ? [{ key: 'stop', label: translate('ui.stop') }]
      : []),
    { key: 'restart', label: translate('ui.restart') },
    ...(['running', 'paused', 'restarting'].includes(row.State)
      ? [{ key: 'kill', label: translate('ui.force_stop'), danger: true }]
      : []),
    ...(row.State === 'running'
      ? [{ key: 'pause', label: translate('ui.pause') }]
      : row.State === 'paused'
        ? [{ key: 'unpause', label: translate('ui.restore_2') }]
        : []),
  ];
  const previousTasks = useRef<Set<string>>(new Set());
  useEffect(() => {
    if (!tasks.data) return;
    const current = new Set(tasks.data.list.map((row) => row.taskId));
    if ([...previousTasks.current].some((id) => !current.has(id))) {
      void client.invalidateQueries({ queryKey: ['docker-images'] });
      void client.invalidateQueries({ queryKey: ['docker-overview'] });
      void client.invalidateQueries({ queryKey: ['compose-projects'] });
      void client.invalidateQueries({ queryKey: ['compose-project-detail'] });
      void client.invalidateQueries({
        queryKey: ['compose-project-revisions'],
      });
    }
    previousTasks.current = current;
  }, [tasks.data, client]);
  const usage = overview.data?.usage;
  const containerBytes = usage?.Containers?.every(
    (row) => row.SizeRw !== undefined && row.SizeRw >= 0,
  )
    ? usage.Containers.reduce((size, row) => size + row.SizeRw!, 0)
    : undefined;
  const volumeBytes = usage?.Volumes?.every(
    (row) => row.UsageData && row.UsageData.Size >= 0,
  )
    ? usage.Volumes.reduce((size, row) => size + row.UsageData!.Size, 0)
    : undefined;
  const space = (size: number | undefined) =>
    size === undefined || size < 0 ? '--' : formatSize(size);
  async function submit() {
    const values = await form.validateFields();
    if (!operation) return;
    await run(async () => {
      const { kind, id } = operation;
      if (kind === 'pull' || kind === 'push') {
        await transfer(kind, values.image, values.registryId);
      } else if (kind === 'container') {
        await request('/api/docker/containers', {
          method: 'POST',
          data: {
            ...values,
            env: values.env?.split(/\r?\n/).filter(Boolean) ?? [],
            command: values.command ? JSON.parse(values.command) : [],
            ports: values.ports ?? [],
            mounts: values.mounts ?? [],
          },
        });
        message.success(translate('ui.container_created'));
      } else if (kind === 'network') {
        await request('/api/docker/networks', { method: 'POST', data: values });
      } else if (kind === 'volume') {
        await request('/api/docker/volumes', {
          method: 'POST',
          data: { name: values.name },
        });
      } else if (kind === 'registry') {
        await request('/api/docker/registries', {
          method: 'POST',
          data: { ...values, id, password: values.password || undefined },
        });
      } else if (kind === 'tag') {
        await request(`/api/docker/images/${id}/tag`, {
          method: 'POST',
          data: values,
        });
      } else if (kind === 'connect') {
        await request(`/api/docker/networks/${id}/connect`, {
          method: 'POST',
          data: values,
        });
      } else if (kind === 'rename') {
        await request(`/api/docker/containers/${id}/action`, {
          method: 'POST',
          data: { action: 'rename', name: values.name },
        });
      } else if (kind === 'exec') {
        const result = await request(`/api/docker/containers/${id}/exec`, {
          method: 'POST',
          data: { command: JSON.parse(values.command) },
        });
        setJsonDetail({
          title: translate('ui.command_execution_result'),
          content: result,
        });
      }
      setOperation(undefined);
    });
  }
  const registryOptions = registryList.data?.map((r) => ({
    value: r.id,
    label: r.name,
  }));
  const error =
    overview.error ||
    containerList.error ||
    imageList.error ||
    networkList.error ||
    volumeList.error ||
    registryList.error ||
    search.error;
  return {
    action,
    actions,
    busy,
    client,
    containerBytes,
    containerImageName,
    containerList,
    containersByImage,
    destroy,
    detail,
    error,
    filter,
    fixedActions,
    form,
    guard,
    imageList,
    imageTask,
    imageView,
    itemName,
    jsonDetail,
    match,
    message,
    modal,
    navigate,
    networkList,
    online,
    open,
    operation,
    overview,
    prune,
    refresh,
    registryList,
    registryOptions,
    run,
    search,
    selected,
    setDetail,
    setImageTask,
    setJsonDetail,
    setKeyword,
    setOperation,
    route,
    imageRoute,
    settingsRoute,
    view,
    resource,
    detailTab,
    setSelected,
    setTask,
    setTerm,
    setTerminal,
    space,
    submit,
    tab,
    task,
    tasks,
    terminal,
    token,
    usage,
    volumeBytes,
    volumeList,
  };
}
export type DockerPageState = ReturnType<typeof useDockerPage>;
