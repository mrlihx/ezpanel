import { t as translate } from '../../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Collapse,
  Form,
  Input,
  Modal,
  Segmented,
  Select,
  Skeleton,
  Space,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  createComposeProject,
  validateComposeProject,
  type ComposeProject,
  type ComposeProjectInput,
} from '../../../api/composeProjects';
import { composeTemplate, composeTemplates } from '../../../api/docker';
import ApplicationSettingsForm from '../../../components/ApplicationSettingsForm';
import { LAYOUT } from '../../../styles/tokens';
import DirectoryPicker from '../../file/DirectoryPicker';
import ComposeEnvEditor from './ComposeEnvEditor';
import ComposeYaml, { composeYamlError } from './ComposeYaml';

type Mode = 'editor' | 'template' | 'external';
type Values = {
  name: string;
  workDir?: string;
  composeFile?: string;
  remark?: string;
  deploy: boolean;
  pull?: boolean;
  removeOrphans?: boolean;
  forceRecreate?: boolean;
};

const modes: { label: string; value: Mode }[] = [
  { label: translate('ui.online_edit'), value: 'editor' },
  { label: translate('ui.create_from_template'), value: 'template' },
  { label: translate('ui.import_local_path'), value: 'external' },
];

export default function ComposeCreateModal({
  initialTemplateId,
  adopt,
  importing,
  onClose,
  onTask,
}: {
  initialTemplateId?: string;
  adopt?: ComposeProject;
  importing?: boolean;
  onClose: () => void;
  onTask: (taskId: string) => void;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm<Values>();
  const [mode, setMode] = useState<Mode>(
    adopt || importing ? 'external' : initialTemplateId ? 'template' : 'editor',
  );
  const [templateId, setTemplateId] = useState(initialTemplateId);
  const [onlineYaml, setOnlineYaml] = useState('services:\n');
  const [templateYaml, setTemplateYaml] = useState<string>();
  const [env, setEnv] = useState('');
  const [variables, setVariables] = useState<Record<string, string>>({});
  const [picker, setPicker] = useState(false);
  const [busy, setBusy] = useState<'validate' | 'submit'>();
  const deploy = Form.useWatch('deploy', form);
  const templates = useQuery({
    queryKey: ['docker-compose-templates'],
    queryFn: composeTemplates,
    enabled: mode === 'template',
  });
  const template = useQuery({
    queryKey: ['compose-template', templateId],
    queryFn: () => composeTemplate(templateId!),
    enabled: mode === 'template' && !!templateId,
  });

  const yaml =
    mode === 'template'
      ? (templateYaml ?? template.data?.yaml ?? '')
      : onlineYaml;
  const local = mode === 'external';
  const templateLoading = mode === 'template' && !template.data;

  async function submit(kind: 'validate' | 'submit') {
    const values = await form.validateFields().catch(() => undefined);
    if (!values || (mode === 'template' && !template.data)) return;
    if (!local && (!yaml.trim() || composeYamlError(yaml))) {
      void message.error(translate('ui.please_fill_in_a_valid_compose_yaml'));
      return;
    }
    const entries = Object.entries(mode === 'template' ? variables : {}).map(
      ([key, value]) => {
        // Compose 把 $$ 作为字面量，保留密码中的美元符号。
        const literal = value
          .replaceAll('\\', '\\\\')
          .replaceAll('"', '\\"')
          .replaceAll('$', () => '$$');
        return `${key}="${literal}"`;
      },
    );
    const data: ComposeProjectInput = {
      ...values,
      source: local ? 'external' : 'managed',
      workDir: values.workDir?.trim() || undefined,
      composeFile: local ? values.composeFile?.trim() || undefined : undefined,
      yaml: local ? undefined : yaml,
      env: local
        ? undefined
        : [env, ...entries].filter(Boolean).join('\n') || undefined,
      templateId: mode === 'template' ? templateId : undefined,
    };
    setBusy(kind);
    try {
      if (kind === 'validate') {
        const result = await validateComposeProject(data);
        if (result.previewOnly) {
          void message.info(
            translate('ui.prechecks_pass_created_by_re_validating_the_actual'),
          );
        } else {
          void message.success(
            translate('ui.compose_configuration_validation'),
          );
        }
      } else {
        const { taskId } = await createComposeProject(data);
        onTask(taskId);
        onClose();
      }
    } catch {
      // 请求错误由统一 API 提示展示。
    } finally {
      setBusy(undefined);
    }
  }

  return (
    <>
      <Modal
        open
        centered
        maskClosable={false}
        width={LAYOUT.toolboxWidth}
        styles={{ body: { maxHeight: '72dvh', overflow: 'auto' } }}
        title={
          adopt
            ? translate('ui.npc_project', adopt.name)
            : local
              ? translate('ui.import_schedule_items')
              : translate('ui.create_item')
        }
        onCancel={onClose}
        okText={
          adopt
            ? translate('ui.confirm_the_tube')
            : local
              ? translate('ui.import_items')
              : translate('ui.create_item_2')
        }
        onOk={() => void submit('submit')}
        okButtonProps={{ disabled: templateLoading || busy === 'validate' }}
        confirmLoading={busy === 'submit'}
        footer={(_, { OkBtn, CancelBtn }) => (
          <>
            <Button
              disabled={templateLoading || busy === 'submit'}
              loading={busy === 'validate'}
              onClick={() => void submit('validate')}
            >
              {translate('ui.verify_configuration')}
            </Button>
            <CancelBtn />
            <OkBtn />
          </>
        )}
      >
        <ApplicationSettingsForm<Values>
          form={form}
          className="compose-form"
          initialValues={{
            name: adopt?.name,
            workDir: adopt?.workDir,
            composeFile: adopt?.composeFile,
            remark: adopt?.remark,
            deploy: !adopt && mode !== 'external',
            removeOrphans: false,
          }}
        >
          {!adopt && (
            <Form.Item label={translate('ui.create_with')}>
              <Segmented<Mode>
                options={modes}
                value={mode}
                onChange={(value) => {
                  setMode(value);
                  form.setFieldValue('deploy', value !== 'external');
                }}
              />
            </Form.Item>
          )}
          <Form.Item
            name="name"
            label={translate('ui.project_name')}
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_name_of_the_item'),
              },
              {
                pattern: /^[a-z0-9][a-z0-9_-]{0,62}$/,
                message: translate(
                  'ui.starts_with_lowercase_letters_or_numbers_using_lowercase',
                ),
              },
            ]}
          >
            <Input disabled={!!adopt} placeholder="my-project" />
          </Form.Item>
          <Form.Item label={translate('ui.working_directory')} required={local}>
            <Space.Compact block>
              <Form.Item
                noStyle
                name="workDir"
                rules={
                  local
                    ? [
                        {
                          required: true,
                          whitespace: true,
                          message: translate(
                            'ui.please_select_a_task_directory',
                          ),
                        },
                      ]
                    : []
                }
              >
                <Input
                  disabled={!!adopt}
                  placeholder={
                    local
                      ? '/opt/my-project'
                      : translate('ui.empty_use_panel_default_directory')
                  }
                />
              </Form.Item>
              {!adopt && (
                <Button onClick={() => setPicker(true)}>
                  {translate('ui.selection')}
                </Button>
              )}
            </Space.Compact>
          </Form.Item>
          {local && (
            <>
              <Form.Item
                name="composeFile"
                label={translate('ui.compose_file')}
              >
                <Input
                  disabled={!!adopt}
                  placeholder={translate(
                    'ui.leave_empty_automatic_recognition_and_also_enter_relative',
                  )}
                />
              </Form.Item>
              <Form.Item label=" ">
                <Alert
                  type="info"
                  message={translate(
                    'ui.select_the_directory_of_existing_files_using_the',
                  )}
                />
              </Form.Item>
            </>
          )}
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input maxLength={256} />
          </Form.Item>
          {mode === 'template' && (
            <>
              <Form.Item label={translate('ui.organization_template')}>
                <Select
                  aria-label={translate('ui.select_the_layout_template')}
                  placeholder={translate('ui.please_select_a_template')}
                  value={templateId}
                  loading={templates.isFetching}
                  options={templates.data?.map(({ id, name }) => ({
                    value: id,
                    label: name,
                  }))}
                  onChange={(next) => {
                    setTemplateId(next);
                    setTemplateYaml(undefined);
                    setVariables({});
                  }}
                />
              </Form.Item>
              {templates.error && (
                <Alert type="error" message={templates.error.message} />
              )}
              {template.error && (
                <Alert type="error" message={template.error.message} />
              )}
              {templateId && template.isPending && <Skeleton active />}
              {template.data?.variables?.map((name) => (
                <Form.Item key={name} label={name}>
                  <Input.Password
                    aria-label={name}
                    autoComplete="new-password"
                    value={variables[name] ?? ''}
                    onChange={(event) =>
                      setVariables({ ...variables, [name]: event.target.value })
                    }
                  />
                </Form.Item>
              ))}
            </>
          )}
          {!local && !templateLoading && (
            <>
              <Form.Item label={translate('ui.organization_of_documentation')}>
                <ComposeYaml
                  id={`compose-create-${mode}-${templateId ?? 'new'}`}
                  value={yaml}
                  onChange={
                    mode === 'template' ? setTemplateYaml : setOnlineYaml
                  }
                />
              </Form.Item>
              <Form.Item label={translate('ui.environmental_variables')}>
                <ComposeEnvEditor value={env} onChange={setEnv} />
              </Form.Item>
            </>
          )}
          <Form.Item
            label={translate('ui.start_project')}
            name="deploy"
            valuePropName="checked"
          >
            <Checkbox>
              {translate('ui.start_immediately_after_creation')}
            </Checkbox>
          </Form.Item>
          {deploy && (
            <Collapse
              size="small"
              items={[
                {
                  key: 'deploy',
                  label: translate('ui.advanced_deployment_options'),
                  children: (
                    <Space wrap>
                      <Form.Item name="pull" valuePropName="checked" noStyle>
                        <Checkbox>
                          {translate('ui.pull_the_image_first')}
                        </Checkbox>
                      </Form.Item>
                      <Form.Item
                        name="removeOrphans"
                        valuePropName="checked"
                        noStyle
                      >
                        <Checkbox>
                          {translate('ui.remove_orphan_container')}
                        </Checkbox>
                      </Form.Item>
                      <Form.Item
                        name="forceRecreate"
                        valuePropName="checked"
                        noStyle
                      >
                        <Checkbox>
                          {translate('ui.force_rebuild_containers')}
                        </Checkbox>
                      </Form.Item>
                    </Space>
                  ),
                },
              ]}
            />
          )}
        </ApplicationSettingsForm>
      </Modal>
      {picker && (
        <DirectoryPicker
          initialPath={form.getFieldValue('workDir') || '/'}
          onClose={() => setPicker(false)}
          onSelect={(path) => {
            form.setFieldValue('workDir', path);
            setPicker(false);
          }}
        />
      )}
    </>
  );
}
