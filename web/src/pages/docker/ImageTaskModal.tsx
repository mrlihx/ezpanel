import { t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  App,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Skeleton,
  Upload,
  theme,
} from 'antd';
import { UploadOutlined } from '@ant-design/icons';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));
export default function ImageTaskModal({
  mode,
  onClose,
  onSubmitted,
}: {
  mode: 'load' | 'build';
  onClose: () => void;
  onSubmitted: (id: string) => void;
}) {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const [form] = Form.useForm();
  const [source, setSource] = useState<'inline' | 'upload' | 'server'>(
    'inline',
  );
  const [content, setContent] = useState('FROM alpine:latest\n');
  const [fileName, setFileName] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <Modal
      open
      title={
        mode === 'load'
          ? translate('ui.import_image')
          : translate('ui.build_images')
      }
      width={mode === 'build' ? 860 : LAYOUT.databaseModalWidth}
      onCancel={onClose}
      confirmLoading={busy}
      okText={translate('ui.commit_tasks')}
      onOk={() => form.submit()}
      styles={{ body: { maxHeight: '70dvh', overflowY: 'auto' } }}
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
        colon={false}
        onFinish={async (values) => {
          if (mode === 'build' && source === 'upload' && !fileName) {
            void message.error(translate('ui.select_a_dockerfile'));
            return;
          }
          setBusy(true);
          try {
            const result = await request<{ taskId: string }>(
              `/api/docker/images/${mode}`,
              {
                method: 'POST',
                data:
                  mode === 'load'
                    ? { path: values.path }
                    : {
                        tag: values.tag,
                        contextPath: values.contextPath ?? '',
                        ...(source === 'server'
                          ? { filePath: values.filePath }
                          : { dockerfile: content }),
                      },
              },
            );
            onSubmitted(result.taskId);
            onClose();
          } finally {
            setBusy(false);
          }
        }}
      >
        {mode === 'load' ? (
          <Form.Item
            name="path"
            label={translate('ui.image_archive')}
            rules={[{ required: true }]}
            extra={translate('ui.fills_out_the_absolute_path_on_the_server')}
          >
            <Input placeholder="/www/backup/images/app.tar.gz" />
          </Form.Item>
        ) : (
          <>
            <Form.Item
              name="tag"
              label={translate('ui.image_name')}
              rules={[{ required: true }]}
            >
              <Input placeholder="my-app:latest" />
            </Form.Item>
            <Form.Item label={translate('ui.dockerfile_source')}>
              <Select
                value={source}
                onChange={setSource}
                options={[
                  { value: 'inline', label: translate('ui.direct_input') },
                  { value: 'upload', label: translate('ui.select_local_file') },
                  { value: 'server', label: translate('ui.server_file') },
                ]}
              />
            </Form.Item>
            {source === 'server' ? (
              <Form.Item
                name="filePath"
                label={translate('ui.dockerfile_path')}
                rules={[{ required: true }]}
              >
                <Input placeholder="/www/project/Dockerfile" />
              </Form.Item>
            ) : (
              <>
                {source === 'upload' && (
                  <Form.Item label={translate('ui.select_file')}>
                    <Upload
                      maxCount={1}
                      showUploadList={false}
                      beforeUpload={async (file) => {
                        if (file.size > 1024 * 1024) {
                          void message.error(
                            translate('ui.dockerfile_must_be_1_mib_or_smaller'),
                          );
                          return false;
                        }
                        setContent(await file.text());
                        setFileName(file.name);
                        return false;
                      }}
                    >
                      <Button icon={<UploadOutlined />}>
                        {translate('ui.select_dockerfile')}
                      </Button>
                    </Upload>
                    {fileName && (
                      <span style={{ marginLeft: 12 }}>{fileName}</span>
                    )}
                  </Form.Item>
                )}
                <Form.Item label="Dockerfile">
                  <div
                    style={{
                      height: 300,
                      border: `1px solid ${token.colorBorder}`,
                      borderRadius: 6,
                      overflow: 'hidden',
                    }}
                  >
                    <Suspense fallback={<Skeleton active />}>
                      <CodeEditor
                        path="docker-build.Dockerfile"
                        value={content}
                        onChange={setContent}
                      />
                    </Suspense>
                  </div>
                </Form.Item>
              </>
            )}
            <Form.Item
              name="contextPath"
              label={translate('ui.build_directory')}
              extra={
                source === 'server'
                  ? translate(
                      'ui.leave_empty_the_dockerfile_directory_and_follow_the',
                    )
                  : translate(
                      'ui.optional_server_directory_where_the_documents_required_by',
                    )
              }
            >
              <Input placeholder="/www/project" />
            </Form.Item>
          </>
        )}
      </Form>
    </Modal>
  );
}
