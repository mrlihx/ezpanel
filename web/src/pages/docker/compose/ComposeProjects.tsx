import { t as translate } from '../../../i18n';
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
} from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Dropdown,
  Empty,
  Flex,
  Input,
  Modal,
  Radio,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
  theme,
  type MenuProps,
} from 'antd';
import {
  Ellipsis,
  FolderOpen,
  ListChecks,
  Plus,
  RefreshCw,
  Upload,
} from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import { Link, matchPath, useBlocker } from 'react-router-dom';
import {
  composeProject,
  composeProjectAction,
  deleteComposeProject,
  listComposeProjects,
  type ComposeDeleteOptions,
  type ComposeProject,
  type ComposeProjectAction,
} from '../../../api/composeProjects';
import { upgradeComposeProject } from '../../../api/docker';
import { formatTime } from '../../../utils/format';
import { ComposeSaveTemplateModal } from '../ComposeTemplates';
import ComposeCreateModal from './ComposeCreateModal';
import ComposeProjectDetail from './ComposeProjectDetail';
import './compose.css';

const projectStatuses = {
  running: { color: 'success', label: translate('ui.running_2') },
  partial: { color: 'warning', label: translate('ui.partially_running') },
  stopped: { color: 'default', label: translate('ui.stopped') },
  error: { color: 'error', label: translate('ui.abnormal_exit') },
};

function projectSource(row: ComposeProject) {
  if (row.source === 'managed') return translate('ui.panel_creation');
  return row.registered
    ? translate('ui.external_numerator')
    : translate('ui.external_findings');
}

const actions = {
  up: translate('ui.start'),
  start: translate('ui.start_existing_container'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
  down: translate('ui.downline_cleanup'),
  pull: translate('ui.pull_the_image'),
  rebuild: translate('ui.force_reconstruction'),
  'pull-up': translate('ui.pull_images_and_rebuild_them'),
  delete: translate('ui.delete_3'),
};

const defaultDelete: ComposeDeleteOptions = {
  removeContainers: true,
  removeVolumes: false,
  removeFiles: false,
};

type ContainerCallbacks = {
  onContainer: (id: string, name: string, tab: string) => void;
  onTerminal: (id: string) => void;
};

export default function ComposeProjects({
  active,
  requestedProject,
  projectTab,
  onProjectTab,
  online,
  onTask,
  onChanged,
  onContainer,
  onTerminal,
}: ContainerCallbacks & {
  active: boolean;
  requestedProject?: string;
  projectTab?: string;
  onProjectTab: (name: string, tab: string) => void;
  online: boolean;
  onTask: (taskId: string) => void;
  onChanged: () => void;
}) {
  const { modal, message } = App.useApp();
  const { token } = theme.useToken();
  const [keyword, setKeyword] = useState('');
  const [status, setStatus] = useState<string>();
  const [selected, setSelected] = useState<string[]>([]);
  const [picking, setPicking] = useState(false);
  const [create, setCreate] = useState<{
    adopt?: ComposeProject;
    importing?: boolean;
  }>();
  const hasDraft = useRef(false);
  const detailPanel = useRef<HTMLElement>(null);
  const [template, setTemplate] = useState<ComposeProject>();
  const [destructive, setDestructive] = useState<{
    action: 'down' | 'delete';
    rows: ComposeProject[];
  }>();
  const [submitted, setSubmitted] = useState<{ name: string; id: string }[]>(
    [],
  );
  const [busy, setBusy] = useState(false);
  const query = useQuery({
    queryKey: ['compose-projects'],
    queryFn: ({ signal }) => listComposeProjects(signal),
    enabled: active,
    refetchInterval: (query) =>
      active && online && !query.state.error ? 12000 : false,
    retry: false,
  });
  const rows = query.data ?? [];
  const term = keyword.trim().toLowerCase();
  const matching = rows.filter(
    (row) =>
      (!status || row.status === status) &&
      (!term ||
        [row.name, row.remark, row.workDir, row.composeFile].some((text) =>
          text?.toLowerCase().includes(term),
        )),
  );
  const picked = rows.filter((row) => selected.includes(row.name));
  const batchMissingConfig = picked.some((item) => item.missingComposeFile);
  const checkedCount = matching.filter((item) =>
    selected.includes(item.name),
  ).length;
  const row =
    rows.find((item) => item.name === requestedProject) ??
    (requestedProject ? undefined : rows[0]);
  const blocker = useBlocker(({ currentLocation, nextLocation }) => {
    if (
      !active ||
      !hasDraft.current ||
      currentLocation.pathname === nextLocation.pathname
    )
      return false;
    const next = matchPath(
      '/docker/compose/projects/:project/:tab?',
      nextLocation.pathname,
    );
    return (
      next?.params.project !== (row ? encodeURIComponent(row.name) : undefined)
    );
  });
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    const confirm = modal.confirm({
      title: translate('ui.the_configuration_has_not_been_saved_are_you'),
      okText: translate('ui.undo_changes_and_leave'),
      cancelText: translate('ui.continue_editing'),
      onOk: () => {
        hasDraft.current = false;
        blocker.proceed();
      },
      onCancel: () => blocker.reset(),
    });
    return () => confirm.destroy();
  }, [blocker, modal]);

  const detail = useQuery({
    queryKey: ['compose-project-detail', row?.name],
    queryFn: ({ signal }) => composeProject(row!.name, signal),
    enabled: active && !!row,
    refetchInterval: (query) =>
      active && online && !query.state.error ? 10000 : false,
    retry: false,
  });

  const updateDirty = useCallback((dirty: boolean) => {
    hasDraft.current = dirty;
  }, []);

  function selectProject(name: string) {
    if (requestedProject !== name) onProjectTab(name, 'editor');
    if (window.matchMedia('(max-width: 900px)').matches) {
      window.requestAnimationFrame(() =>
        detailPanel.current?.scrollIntoView({ block: 'start' }),
      );
    }
  }

  async function perform(
    action: ComposeProjectAction | 'delete',
    targets: ComposeProject[],
    options = defaultDelete,
    removeImages = false,
  ) {
    setBusy(true);
    const result = await Promise.allSettled(
      targets.map((row) =>
        action === 'delete'
          ? deleteComposeProject(row.name, options)
          : composeProjectAction(row.name, {
              action,
              removeVolumes: options.removeVolumes,
              removeImages,
            }),
      ),
    );
    setBusy(false);
    const submitted = result.flatMap((item, index) =>
      item.status === 'fulfilled'
        ? [{ name: targets[index].name, id: item.value.taskId }]
        : [],
    );
    if (submitted.length) {
      setSelected((current) =>
        current.filter((name) => !submitted.some((item) => item.name === name)),
      );
      if (targets.length > 1) setSubmitted(submitted);
      onTask(submitted[0].id);
    }
    if (targets.length > 1) {
      const failed = result.length - submitted.length;
      const summary = translate(
        'ui.submitted_a_mission_failed_to_submit_one',
        submitted.length,
        failed,
      );
      if (failed) void message.warning(summary);
      else void message.success(summary);
    }
    return submitted.length > 0;
  }

  function choose(
    action: ComposeProjectAction | 'delete',
    targets: ComposeProject[],
  ) {
    if (action === 'delete' || action === 'down') {
      setDestructive({ action, rows: targets });
      return;
    }
    const label = actions[action];
    if (action === 'up' || action === 'start' || action === 'pull') {
      void perform(action, targets);
      return;
    }
    modal.confirm({
      title: `${label}${targets.length === 1 ? `「${targets[0].name}」` : translate('ui.here_projects', targets.length)}？`,
      content:
        action === 'stop'
          ? translate('ui.containers_and_networks_will_be_retained')
          : translate(
              'ui.project_services_may_be_interrupted_briefly_during_the',
            ),
      onOk: () => perform(action, targets).then(() => undefined),
    });
  }

  const batch: MenuProps['items'] = [
    { key: 'up', label: translate('ui.batch_start') },
    { key: 'stop', label: translate('ui.batch_stopped') },
    { key: 'restart', label: translate('ui.batch_restart') },
    { type: 'divider' },
    {
      key: 'delete',
      label: batchMissingConfig
        ? translate('ui.include_missing_items_in_the_configuration_remove_them')
        : translate('ui.batch_delete'),
      disabled: batchMissingConfig,
      danger: true,
    },
  ];

  return (
    <>
      <Flex justify="space-between" gap={12} wrap className="compose-toolbar">
        <Space wrap>
          <Button
            type="primary"
            icon={<Plus size={16} />}
            disabled={!online}
            onClick={() => setCreate({})}
          >
            {translate('ui.create')}
          </Button>
          <Button
            icon={<Upload size={15} />}
            disabled={!online}
            onClick={() => setCreate({ importing: true })}
          >
            {translate('ui.import_2')}
          </Button>
          <Button
            icon={<ListChecks size={16} />}
            type={picking ? 'primary' : 'default'}
            aria-pressed={picking}
            onClick={() => {
              setPicking(!picking);
              if (picking) setSelected([]);
            }}
          >
            {picking
              ? translate('ui.quit_multiple_selection')
              : translate('ui.multiple_selections')}
          </Button>
          {picking && (
            <Dropdown
              trigger={['click']}
              disabled={!picked.length || busy || !online}
              menu={{
                items: batch,
                onClick: ({ key }) =>
                  choose(key as ComposeProjectAction | 'delete', picked),
              }}
            >
              <Button>
                {translate('ui.batch_operations')}
                {picked.length ? ` (${picked.length})` : ''}
              </Button>
            </Dropdown>
          )}
        </Space>
        <Space wrap>
          <Input.Search
            aria-label={translate('ui.search_and_organise_items')}
            placeholder={translate(
              'ui.search_for_project_name_comment_or_path',
            )}
            allowClear
            value={keyword}
            onChange={(event) => setKeyword(event.target.value)}
          />
          <Select
            aria-label={translate('ui.filter_status')}
            placeholder={translate('ui.all_status')}
            style={{ width: 126 }}
            allowClear
            value={status}
            options={Object.entries(projectStatuses).map(([value, item]) => ({
              value,
              label: item.label,
            }))}
            onChange={setStatus}
          />
          <Button
            icon={<RefreshCw size={15} />}
            aria-label={translate('ui.refresh_schedule_items')}
            loading={query.isFetching || detail.isFetching}
            onClick={() => {
              void query.refetch();
              if (row) void detail.refetch();
            }}
          />
        </Space>
      </Flex>
      {query.error && (
        <Alert
          className="compose-toolbar"
          showIcon
          type="error"
          message={query.error.message}
        />
      )}
      {!!submitted.length && (
        <Alert
          className="compose-toolbar"
          type="info"
          showIcon
          closable
          onClose={() => setSubmitted([])}
          message={
            <Space wrap>
              <span>{translate('ui.batch_tasks')}</span>
              {submitted.map(({ id, name }) => (
                <Button
                  key={id}
                  type="link"
                  size="small"
                  onClick={() => onTask(id)}
                >
                  {name}
                </Button>
              ))}
            </Space>
          }
        />
      )}
      <div
        className="compose-workspace"
        style={
          {
            '--compose-surface': token.colorBgContainer,
            '--compose-radius': `${token.borderRadiusLG}px`,
            '--compose-shadow': token.boxShadowTertiary,
            '--compose-border': token.colorBorderSecondary,
            '--compose-selected': token.colorFillQuaternary,
            '--compose-hover': token.colorFillTertiary,
            '--compose-ink': token.colorText,
            '--compose-muted': token.colorTextSecondary,
            '--compose-accent': token.colorPrimary,
            '--compose-success': token.colorSuccessText,
            '--compose-warning': token.colorWarningText,
            '--compose-error': token.colorErrorText,
          } as CSSProperties
        }
      >
        <aside
          className="compose-panel compose-project-list"
          aria-label={translate('ui.item_organization')}
        >
          <div className="compose-list-heading">
            <Space size={8}>
              {picking && (
                <Checkbox
                  aria-label={translate('ui.select_the_filter_result')}
                  disabled={!matching.length}
                  checked={
                    !!matching.length && checkedCount === matching.length
                  }
                  indeterminate={
                    checkedCount > 0 && checkedCount < matching.length
                  }
                  onChange={({ target }) => {
                    const visible = new Set(matching.map((item) => item.name));
                    setSelected((keys) =>
                      target.checked
                        ? Array.from(new Set([...keys, ...visible]))
                        : keys.filter((name) => !visible.has(name)),
                    );
                  }}
                />
              )}
              <Typography.Text strong>
                {translate('ui.item_organization')}
              </Typography.Text>
            </Space>
            <Typography.Text type="secondary">
              {matching.length}
            </Typography.Text>
          </div>
          {query.isLoading ? (
            <Skeleton active paragraph={{ rows: 4 }} />
          ) : !matching.length ? (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={
                term || status
                  ? translate('ui.no_eligible_projects')
                  : translate(
                      'ui.there_are_no_organizational_items_for_the_time',
                    )
              }
            />
          ) : (
            <ul className="compose-project-items">
              {matching.map((item) => {
                const current = item.name === row?.name;
                const statusInfo = projectStatuses[item.status];
                return (
                  <li
                    key={item.name}
                    className={current ? 'compose-project-current' : undefined}
                  >
                    <div className="compose-project-line">
                      {picking && (
                        <Checkbox
                          checked={selected.includes(item.name)}
                          aria-label={translate('ui.selection_2', item.name)}
                          onChange={({ target }) =>
                            setSelected((keys) =>
                              target.checked
                                ? [...keys, item.name]
                                : keys.filter((key) => key !== item.name),
                            )
                          }
                        />
                      )}
                      <button
                        type="button"
                        className="compose-project-button"
                        aria-current={current ? 'true' : undefined}
                        onClick={() => selectProject(item.name)}
                      >
                        <span className="compose-project-name">
                          {item.name}
                        </span>
                        <span className="compose-project-meta">
                          <span>{projectSource(item)}</span>
                          <span
                            className="compose-project-state"
                            data-state={online ? item.status : undefined}
                          >
                            {online
                              ? `${statusInfo.label} ${item.running}/${item.total}`
                              : translate('ui.docker_offline')}
                          </span>
                        </span>
                      </button>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
          <div className="compose-list-footer">
            <Link to="/docker/containers">
              {translate('ui.view_containers')}
            </Link>
          </div>
        </aside>
        <section
          className="compose-panel compose-workspace-detail"
          ref={detailPanel}
          aria-label={translate('ui.details_of_the_organization_of_items')}
        >
          {row ? (
            <>
              <header className="compose-project-header">
                <div className="compose-project-identity">
                  <div className="compose-project-title">
                    <h3>{row.name}</h3>
                    <Tag>{projectSource(row)}</Tag>
                  </div>
                  <div className="compose-project-meta">
                    {!!row.createdAt && !row.createdAt.startsWith('0001-') && (
                      <span>
                        {translate('ui.created_on')}
                        {formatTime(row.createdAt)}
                      </span>
                    )}
                    {!!row.updatedAt &&
                      !row.updatedAt.startsWith('0001-') &&
                      row.updatedAt !== row.createdAt && (
                        <span>
                          {translate('ui.update_on')}
                          {formatTime(row.updatedAt)}
                        </span>
                      )}
                    {row.remark && <span>{row.remark}</span>}
                  </div>
                </div>
                <Space wrap align="center" className="compose-project-actions">
                  <Tag
                    color={
                      online ? projectStatuses[row.status].color : 'default'
                    }
                  >
                    {online
                      ? `${projectStatuses[row.status].label} ${row.running}/${row.total}`
                      : translate('ui.docker_is_not_running')}
                  </Tag>
                  <Button
                    disabled={!online || busy}
                    onClick={() =>
                      choose(
                        row.running > 0 && row.running === row.total
                          ? 'stop'
                          : 'up',
                        [row],
                      )
                    }
                  >
                    {row.running > 0 && row.running === row.total
                      ? translate('ui.stop')
                      : translate('ui.start')}
                  </Button>
                  <Button
                    disabled={!online || busy || row.missingComposeFile}
                    onClick={() =>
                      modal.confirm({
                        title: translate('ui.rip_and_rebuild_2', row.name),
                        content: translate(
                          'ui.the_service_will_be_temporarily_interrupted_by_executing',
                        ),
                        onOk: async () => {
                          setBusy(true);
                          try {
                            const { taskId } = await upgradeComposeProject(
                              row.name,
                            );
                            onTask(taskId);
                            onChanged();
                          } finally {
                            setBusy(false);
                          }
                        },
                      })
                    }
                  >
                    {translate('ui.rip_and_rebuild')}
                  </Button>
                  {row.workDir && (
                    <Link
                      className="compose-directory-link"
                      to={`/files?path=${encodeURIComponent(row.workDir)}`}
                      title={row.workDir}
                    >
                      <FolderOpen size={15} />
                      {translate('ui.contents')}
                    </Link>
                  )}
                  <Dropdown
                    trigger={['click']}
                    menu={{
                      items: [
                        {
                          key: 'restart',
                          label: translate('ui.restart'),
                          disabled: !online || busy,
                        },
                        {
                          key: 'pull-up',
                          label: translate('ui.pull_images_and_rebuild_them'),
                          disabled: !online || busy,
                        },
                        {
                          key: 'down',
                          label: translate('ui.downline_cleanup'),
                          disabled: !online || busy,
                        },
                        ...(!row.registered
                          ? [
                              {
                                key: 'adopt',
                                label: translate('ui.nail'),
                                disabled: !online || !row.workDir,
                              },
                            ]
                          : []),
                        {
                          key: 'template',
                          label: translate('ui.save_as_template'),
                          disabled: !detail.data || !!detail.data.fileError,
                        },
                        { type: 'divider' },
                        {
                          key: 'delete',
                          label: translate('ui.delete_project'),
                          danger: true,
                          disabled: busy || (!online && !row.registered),
                        },
                      ],
                      onClick: ({ key }) => {
                        if (key === 'adopt') setCreate({ adopt: row });
                        else if (key === 'template') setTemplate(row);
                        else
                          choose(key as ComposeProjectAction | 'delete', [
                            detail.data ?? row,
                          ]);
                      },
                    }}
                  >
                    <Button
                      icon={<Ellipsis size={17} />}
                      aria-label={translate('ui.more_organization_operations')}
                    />
                  </Dropdown>
                </Space>
              </header>
              {detail.data ? (
                <ComposeProjectDetail
                  key={row.name}
                  project={detail.data}
                  tab={projectTab ?? 'editor'}
                  onTabChange={(next) => onProjectTab(row.name, next)}
                  active={active}
                  online={online}
                  onTask={onTask}
                  onChanged={onChanged}
                  onContainer={onContainer}
                  onTerminal={onTerminal}
                  onDirtyChange={updateDirty}
                />
              ) : detail.error ? (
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
              ) : (
                <Skeleton active />
              )}
            </>
          ) : query.isLoading ? (
            <Skeleton active />
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={
                requestedProject
                  ? translate(
                      'ui.no_organization_items_were_found_and_other_items',
                      requestedProject,
                    )
                  : translate('ui.please_select_or_create_a_grouping_item')
              }
            />
          )}
        </section>
      </div>
      {create && (
        <ComposeCreateModal
          adopt={create.adopt}
          importing={create.importing}
          onTask={onTask}
          onClose={() => setCreate(undefined)}
        />
      )}
      {template && (
        <ComposeSaveTemplateModal
          project={template}
          onClose={() => setTemplate(undefined)}
        />
      )}
      {destructive && (
        <DestructiveModal
          action={destructive.action}
          online={online}
          rows={destructive.rows}
          busy={busy}
          onClose={() => setDestructive(undefined)}
          onSubmit={async (options, images) => {
            if (
              await perform(
                destructive.action,
                destructive.rows,
                options,
                images,
              )
            ) {
              setDestructive(undefined);
            }
          }}
        />
      )}
    </>
  );
}

function DestructiveModal({
  action,
  online,
  rows,
  busy,
  onClose,
  onSubmit,
}: {
  action: 'down' | 'delete';
  online: boolean;
  rows: ComposeProject[];
  busy: boolean;
  onClose: () => void;
  onSubmit: (options: ComposeDeleteOptions, images: boolean) => Promise<void>;
}) {
  const deleting = action === 'delete';
  const registered = rows.every((row) => row.registered);
  const missing = deleting && rows.some((row) => row.missingComposeFile);
  const [options, setOptions] = useState<ComposeDeleteOptions>({
    ...defaultDelete,
    removeContainers: !deleting || online || !registered,
  });
  const [images, setImages] = useState(false);
  const cleanup = options.removeContainers;
  const subject =
    rows.length === 1
      ? `「${rows[0].name}」`
      : translate('ui.here_projects', rows.length);
  const allowFileRemoval =
    deleting && !missing && rows.length === 1 && rows[0].canRemoveFiles;
  const needsConfirmationName =
    options.removeFiles || (missing && !!options.allowMissingConfig);

  return (
    <Modal
      open
      centered
      title={`${actions[action]}${subject}？`}
      okText={
        deleting && !cleanup ? translate('ui.cancel_the_tube') : actions[action]
      }
      onCancel={onClose}
      onOk={() => void onSubmit(options, images)}
      confirmLoading={busy}
      okButtonProps={{
        danger: true,
        disabled:
          (cleanup && (!online || (missing && !options.allowMissingConfig))) ||
          (needsConfirmationName && options.confirmName !== rows[0].name),
      }}
    >
      <Flex vertical gap={12}>
        {deleting && registered ? (
          <Radio.Group
            value={cleanup ? 'cleanup' : 'unregister'}
            onChange={(event) =>
              setOptions({
                ...defaultDelete,
                removeContainers: event.target.value === 'cleanup',
              })
            }
          >
            <Space direction="vertical">
              <Radio value="cleanup" disabled={!online}>
                {translate('ui.remove_items_and_clear_associated_containers')}
                {missing ? '' : translate('ui.network_2')}
              </Radio>
              <Radio value="unregister">
                {translate('ui.cancel_the_tube_only')}
              </Radio>
            </Space>
          </Radio.Group>
        ) : (
          <Typography.Text>
            {missing
              ? translate(
                  'ui.stops_and_removes_the_project_associated_container',
                )
              : translate(
                  'ui.stop_and_remove_containers_and_the_default_network',
                )}
          </Typography.Text>
        )}
        {cleanup && missing && (
          <>
            <Alert
              type="warning"
              showIcon
              message={translate('ui.compose_file_missing')}
              description={translate(
                'ui.only_containers_matching_the_labels_of_the_project',
              )}
            />
            <Checkbox
              checked={!!options.allowMissingConfig}
              onChange={(event) =>
                setOptions({
                  ...options,
                  allowMissingConfig: event.target.checked,
                })
              }
            >
              {translate('ui.confirm_cleanup_by_schedule_tab')}
            </Checkbox>
          </>
        )}
        {cleanup && !missing && (
          <Checkbox
            checked={options.removeVolumes}
            onChange={(event) =>
              setOptions({ ...options, removeVolumes: event.target.checked })
            }
          >
            {translate('ui.delete_project_data_files_simultaneously')}
          </Checkbox>
        )}
        {cleanup && allowFileRemoval && (
          <Checkbox
            checked={options.removeFiles}
            onChange={(event) =>
              setOptions({ ...options, removeFiles: event.target.checked })
            }
          >
            {translate('ui.remove_both_the_working_directory_and_the_file')}
          </Checkbox>
        )}
        {cleanup &&
          deleting &&
          !missing &&
          rows.length === 1 &&
          !allowFileRemoval && (
            <Typography.Text type="secondary">
              {translate('ui.only_the_item_specific_directory_created_by_the')}
            </Typography.Text>
          )}
        {needsConfirmationName && (
          <Input
            aria-label={translate('ui.confirm_clean_up_project_name')}
            placeholder={translate(
              'ui.enter_the_name_of_the_item_confirmed',
              rows[0].name,
            )}
            value={options.confirmName}
            onChange={(event) =>
              setOptions({ ...options, confirmName: event.target.value })
            }
          />
        )}
        {!deleting && (
          <Checkbox
            checked={images}
            onChange={(event) => setImages(event.target.checked)}
          >
            {translate('ui.remove_local_project_images_simultaneously')}
          </Checkbox>
        )}
        {deleting && !cleanup && (
          <Alert
            type="info"
            message={translate(
              'ui.packagings_and_documents_will_be_kept_operating_packagings',
            )}
          />
        )}
        {(options.removeVolumes || options.removeFiles) && (
          <Alert
            type="warning"
            showIcon
            message={translate(
              'ui.selected_volumes_and_directories_will_be_deleted_permanently',
            )}
          />
        )}
      </Flex>
    </Modal>
  );
}
