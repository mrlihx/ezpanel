import { t as translate } from '../../i18n';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Skeleton,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { projectRegistry, saveProjectRegistry } from '../../api/website';

const pipSources = [
  {
    label: translate('ui.pypi_official_source'),
    value: 'https://pypi.org/simple',
  },
  {
    label: translate('ui.qinghua_university'),
    value: 'https://pypi.tuna.tsinghua.edu.cn/simple',
  },
  {
    label: translate('ui.aliyun'),
    value: 'https://mirrors.aliyun.com/pypi/simple',
  },
  {
    label: translate('ui.chinese_university_of_science_and_technology'),
    value: 'https://mirrors.ustc.edu.cn/pypi/simple',
  },
];

const npmSources = [
  {
    label: translate('ui.npm_official_source'),
    value: 'https://registry.npmjs.org/',
  },
  { label: 'npmmirror', value: 'https://registry.npmmirror.com/' },
];

export default function ProjectRegistryModal({
  id,
  isNode,
  onClose,
}: {
  id: string;
  isNode: boolean;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<{ source: string; url?: string }>();
  const selected = Form.useWatch('source', form);
  const sources = isNode ? npmSources : pipSources;
  const queryKey = ['project-registry', id];
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => projectRegistry(id, signal),
  });
  const save = useMutation({
    mutationFn: (url: string) => saveProjectRegistry(id, url),
    onSuccess: (data) => {
      client.setQueryData(queryKey, data);
      void client.invalidateQueries({ queryKey: ['project-service', id] });
      void message.success(translate('ui.project_mirror_source_saved'));
      onClose();
    },
  });
  const current = query.data?.url ?? '';
  const initial =
    current && !sources.some((source) => source.value === current)
      ? { source: 'custom', url: current }
      : { source: current };
  return (
    <Modal
      open
      title={
        isNode
          ? translate('ui.npm_source_settings')
          : translate('ui.pip_source_settings')
      }
      okText={translate('ui.save_2')}
      onOk={() => form.submit()}
      onCancel={onClose}
      confirmLoading={save.isPending}
      okButtonProps={{ disabled: !query.data }}
    >
      {query.error ? (
        <Alert
          type="error"
          message={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      ) : !query.data ? (
        <Skeleton active paragraph={{ rows: 1 }} />
      ) : (
        <Form
          form={form}
          layout="vertical"
          initialValues={initial}
          onFinish={({ source, url }) =>
            save.mutate(source === 'custom' ? url!.trim() : source)
          }
        >
          <Form.Item label={translate('ui.mirror_source')} name="source">
            <Select
              options={[
                {
                  label: translate('ui.use_running_environment_default_source'),
                  value: '',
                },
                ...sources.map(({ label, value }) => ({
                  label: `${label} · ${value}`,
                  value,
                })),
                { label: translate('ui.custom_source'), value: 'custom' },
              ]}
            />
          </Form.Item>
          {selected === 'custom' && (
            <Form.Item
              label={translate('ui.image_address')}
              name="url"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: translate('ui.please_enter_the_image_address'),
                },
              ]}
            >
              <Input
                placeholder={
                  isNode
                    ? 'https://registry.example.com/'
                    : 'https://pypi.example.com/simple'
                }
                maxLength={2048}
              />
            </Form.Item>
          )}
          <Typography.Text type="secondary">
            {translate(
              'ui.new_dependent_installation_tasks_immediately_use_the_selected',
            )}
          </Typography.Text>
        </Form>
      )}
    </Modal>
  );
}
