import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useEffect, useState } from 'react';
import { Alert, App, Button, Form, Input, Space } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  changePythonPackage,
  changeNodePackage,
  nodePackages,
  pythonPackages,
  savePythonRequirements,
  type PythonPackage,
  type Website,
} from '../../api/website';
import { waitForTask } from '../../api/task';
import ContentSizedTable from '../../components/ContentSizedTable';
import { useMessageBox } from '../../stores/messageBox';
import ProjectRegistryModal from './ProjectRegistryModal';

export default function ProjectDependencies({ site }: { site: Website }) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<{ name: string; version?: string }>();
  const [taskId, setTaskId] = useState<string>();
  const [registryOpen, setRegistryOpen] = useState(false);
  const [requirementsDraft, setRequirementsDraft] = useState<string>();
  const { id, runtimeEnvironment, runtimeLaunch } = site;
  const isNode = site.projectType === 'nodejs';
  const manifest = useQuery({
    queryKey: ['node-project-manifest', id],
    queryFn: ({ signal }) => nodePackages(id, signal),
    enabled: isNode,
  });
  const packages = useQuery({
    queryKey: ['python-project-packages', id, runtimeEnvironment],
    queryFn: ({ signal }) => pythonPackages(id, signal),
    enabled: !isNode,
  });
  const requirementsFile =
    requirementsDraft ?? packages.data?.file ?? 'requirements.txt';
  const requirements = useMutation({
    mutationFn: (file: string) => savePythonRequirements(id, file),
    onSuccess: async ({ file }) => {
      const result = await packages.refetch();
      setRequirementsDraft(result.isSuccess ? undefined : file);
      void message.success(translate('ui.reliance_on_file_saved'));
    },
  });
  const operation = useMutation({
    mutationFn: (data: Parameters<typeof changeNodePackage>[1]) =>
      isNode
        ? changeNodePackage(id, data)
        : changePythonPackage(id, {
            ...data,
            action: data.action === 'uninstall' ? 'uninstall' : 'install',
          }),
    onSuccess: ({ taskId }, data) => {
      setTaskId(taskId);
      if (data.action === 'install') form.resetFields();
    },
  });
  const result = useQuery({
    queryKey: ['project-package-task', taskId],
    queryFn: ({ signal }) => waitForTask(taskId!, signal),
    enabled: !!taskId,
  });
  const status = result.data?.status;
  useEffect(() => {
    if (status && status !== 'running')
      void client.invalidateQueries({
        queryKey: [
          isNode ? 'node-project-manifest' : 'python-project-packages',
          id,
        ],
      });
  }, [status, client, id, isNode]);
  const busy =
    requirements.isPending ||
    operation.isPending ||
    (!!taskId && (!status || status === 'running') && !result.isError);
  const missingManifest = isNode && !manifest.data?.exists;
  const rows = isNode
    ? [
        ...Object.entries(manifest.data?.dependencies ?? {}).map(
          ([name, version]) => ({
            name,
            version,
            scope: t('ui.production_dependencies'),
          }),
        ),
        ...Object.entries(manifest.data?.devDependencies ?? {}).map(
          ([name, version]) => ({
            name,
            version,
            scope: t('ui.development_dependencies'),
          }),
        ),
      ]
    : packages.data?.list;
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {!isNode && (
        <>
          <Form
            layout="inline"
            style={{ rowGap: 12 }}
            onFinish={() => requirements.mutate(requirementsFile)}
          >
            <Form.Item
              label={translate('ui.reliance_file')}
              htmlFor="python-requirements-file"
            >
              <Input
                id="python-requirements-file"
                value={requirementsFile}
                onChange={(event) => setRequirementsDraft(event.target.value)}
                placeholder={translate(
                  'ui.relative_path_in_the_project_directory',
                )}
                disabled={busy || packages.isPending}
                maxLength={4096}
              />
            </Form.Item>
            <Form.Item>
              <Button
                htmlType="submit"
                loading={requirements.isPending}
                disabled={
                  busy ||
                  packages.isFetching ||
                  requirementsFile === packages.data?.file
                }
              >
                {translate('ui.save_dependent_files')}
              </Button>
            </Form.Item>
          </Form>
          {packages.data && !packages.data.fileExists && (
            <Alert
              type="info"
              message={translate(
                'ui.no_dependent_file_found',
                packages.data.file,
              )}
            />
          )}
        </>
      )}
      {isNode && (
        <Button
          disabled={busy || !manifest.data?.exists}
          onClick={() => operation.mutate({ action: 'sync', name: '' })}
        >
          {translate('ui.installation_projects_depend_on')}
        </Button>
      )}
      <Form
        form={form}
        layout="inline"
        style={{ rowGap: 12 }}
        onFinish={(values) =>
          operation.mutate({ ...values, action: 'install' })
        }
      >
        <Form.Item
          name="name"
          rules={[
            {
              required: true,
              whitespace: true,
              message: translate('ui.please_enter_the_package_name'),
            },
          ]}
        >
          <Input
            aria-label={translate('ui.package_name')}
            disabled={missingManifest}
            placeholder={
              isNode
                ? translate('ui.package_name_e_g_express')
                : translate('ui.package_name_e_g_flash')
            }
            maxLength={isNode ? 214 : 128}
          />
        </Form.Item>
        <Form.Item name="version">
          <Input
            aria-label={translate('ui.version')}
            placeholder={translate('ui.version_optional')}
            maxLength={64}
            disabled={missingManifest}
          />
        </Form.Item>
        <Form.Item>
          <Space wrap>
            <Button
              type="primary"
              htmlType="submit"
              loading={busy}
              disabled={missingManifest}
            >
              {isNode
                ? translate('ui.install_modules')
                : translate('ui.installation_dependence')}
            </Button>
            <Button disabled={busy} onClick={() => setRegistryOpen(true)}>
              {isNode
                ? translate('ui.npm_source_settings')
                : translate('ui.pip_source_settings')}
            </Button>
          </Space>
        </Form.Item>
      </Form>
      {registryOpen && (
        <ProjectRegistryModal
          id={id}
          isNode={isNode}
          onClose={() => setRegistryOpen(false)}
        />
      )}
      {taskId && (
        <Alert
          showIcon
          type={
            result.isError || status === 'failed' || status === 'interrupted'
              ? 'error'
              : status === 'success'
                ? 'success'
                : 'info'
          }
          message={
            result.error?.message ||
            result.data?.errorMsg ||
            (status === 'success'
              ? translate('ui.the_operation_has_been_completed_and_the_running')
              : translate('ui.reliance_operations_are_under_way'))
          }
          action={
            <Button
              size="small"
              onClick={() => useMessageBox.getState().show(taskId)}
            >
              {translate('ui.view_log')}
            </Button>
          }
        />
      )}
      {(manifest.error || packages.error) && (
        <Alert
          type="error"
          message={(manifest.error || packages.error)?.message}
        />
      )}
      {isNode && manifest.data && !manifest.data.exists && (
        <Alert type="info" message={translate('ui.please_upload_first')} />
      )}
      <ContentSizedTable<PythonPackage & { scope?: string }>
        fillColumn="name"
        rowKey={(row) => row.name + (row.scope ?? '')}
        size="small"
        loading={isNode ? manifest.isLoading : packages.isLoading}
        dataSource={rows}
        pagination={{ defaultPageSize: 10, showSizeChanger: true }}
        locale={{ emptyText: translate('ui.not_dependent_for_now') }}
        columns={[
          { title: translate('ui.package_name'), dataIndex: 'name' },
          ...(isNode
            ? [
                {
                  title: translate('ui.version_declaration'),
                  dataIndex: 'version',
                },
                { title: translate('ui.type'), dataIndex: 'scope' },
              ]
            : [
                {
                  title: translate('ui.project_requirements'),
                  dataIndex: 'requirement',
                  render: (value?: string) => (
                    <span style={{ whiteSpace: 'pre-wrap' }}>
                      {value || '—'}
                    </span>
                  ),
                },
                {
                  title: translate('ui.installed_version'),
                  dataIndex: 'version',
                  render: (value: string) =>
                    value || translate('ui.not_installed'),
                },
              ]),
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            render: (_, row) => {
              const name = row.name.toLowerCase();
              const required =
                name === 'pip' ||
                (name === 'gunicorn' && runtimeLaunch === 'gunicorn') ||
                (name === 'pyuwsgi' && runtimeLaunch === 'uwsgi');
              return (
                <Space size={0}>
                  {isNode && (
                    <Button
                      type="link"
                      disabled={busy}
                      onClick={() =>
                        modal.confirm({
                          title: translate('ui.update_2', row.name),
                          content: translate(
                            'ui.the_latest_version_of_the_software_repository_will',
                          ),
                          onOk: async () => {
                            await operation.mutateAsync({
                              action: 'update',
                              name: row.name,
                            });
                          },
                        })
                      }
                    >
                      {translate('ui.update')}
                    </Button>
                  )}
                  <Button
                    type="link"
                    danger
                    disabled={busy || (!isNode && (required || !row.version))}
                    onClick={() =>
                      modal.confirm({
                        title: translate('ui.uninstall_2', row.name),
                        onOk: async () => {
                          await operation.mutateAsync({
                            action: 'uninstall',
                            name: row.name,
                          });
                        },
                      })
                    }
                  >
                    {translate('ui.uninstall')}
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />
    </Space>
  );
}
