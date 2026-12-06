import { t as translate } from '../../i18n';
import { useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Form,
  Input,
  Modal,
  Progress,
  Space,
  Typography,
} from 'antd';
import { FileOutlined, FolderOutlined } from '@ant-design/icons';
import { fileTask, resumeUploadThreshold, type Batch } from '../../api/file';
import { LAYOUT } from '../../styles/tokens';
import {
  droppedEntries,
  pickedEntries,
  type UploadEntry,
} from './uploadEntries';

export default function ImportModal({
  type,
  path,
  onClose,
  initialEntries,
  onUpload,
  uploadProgress,
  onStarted,
}: {
  type: 'upload' | 'download' | 'git';
  path: string;
  onClose: () => void;
  initialEntries: UploadEntry[];
  onUpload: (entries: UploadEntry[], overwrite: boolean) => Promise<Batch>;
  uploadProgress: number;
  onStarted: (id: string) => void;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [saving, setSaving] = useState(false);
  const [queue, setQueue] = useState(initialEntries);
  const [overwrite, setOverwrite] = useState(false);
  const [readError, setReadError] = useState(false);
  const [reading, setReading] = useState(false);
  const [uploadFailures, setUploadFailures] = useState<Batch['results']>([]);
  const filesRef = useRef<HTMLInputElement>(null);
  const directoriesRef = useRef<HTMLInputElement>(null);
  const add = (entries: UploadEntry[]) =>
    setQueue((previous) => [
      ...new Map(
        [...previous, ...entries].map((item) => [item.path, item]),
      ).values(),
    ]);
  return (
    <Modal
      open
      title={
        type === 'upload'
          ? translate('ui.uploading_files_folders')
          : type === 'download'
            ? translate('ui.url_link_download')
            : translate('ui.gent_repository_clones')
      }
      width={LAYOUT.shellWidth}
      maskClosable={false}
      onCancel={() => {
        if (!saving) onClose();
      }}
      closable={!saving}
      keyboard={!saving}
      cancelButtonProps={{ disabled: saving }}
      confirmLoading={saving}
      okText={
        type === 'upload'
          ? uploadFailures.length
            ? translate('ui.retry_unfinished_items')
            : translate('ui.start_uploading')
          : type === 'download'
            ? translate('ui.download_3')
            : translate('ui.cloning')
      }
      okButtonProps={{
        disabled: type === 'upload' && (!queue.length || reading),
      }}
      cancelText={translate('ui.cancel_2')}
      onOk={async () => {
        if (type === 'upload') {
          setSaving(true);
          try {
            const result = await onUpload(queue, overwrite);
            if (result.successCount)
              void message.success(
                translate('ui.uploaded_items', result.successCount),
              );
            const failures = result.results.filter((row) => row.code !== 0);
            if (!failures.length) {
              onClose();
            } else {
              const failedPaths = new Set(failures.map((row) => row.target));
              setQueue((previous) =>
                previous.filter((entry) => failedPaths.has(entry.path)),
              );
              setUploadFailures(failures);
            }
          } finally {
            setSaving(false);
          }
          return;
        }
        const values = await form.validateFields();
        setSaving(true);
        try {
          const result = await fileTask('/remote', {
            type,
            dir: path,
            name: values.name,
            url: values.url,
            branch: values.branch || '',
          });
          onClose();
          onStarted(result.taskId);
        } finally {
          setSaving(false);
        }
      }}
    >
      {type === 'upload' ? (
        <div
          onDragOver={(event) => event.preventDefault()}
          onDrop={(event) => {
            event.preventDefault();
            event.stopPropagation();
            if (saving || reading) return;
            setReadError(false);
            setReading(true);
            void droppedEntries(event.dataTransfer)
              .then(add, () => setReadError(true))
              .finally(() => setReading(false));
          }}
        >
          <Typography.Paragraph style={{ overflowWrap: 'anywhere' }}>
            {translate('ui.upload_to')}
            <Typography.Text code>{path}</Typography.Text>
          </Typography.Paragraph>
          <input
            ref={filesRef}
            type="file"
            multiple
            hidden
            onChange={(event) => {
              add(pickedEntries(event.currentTarget.files));
              event.currentTarget.value = '';
            }}
          />
          <input
            ref={directoriesRef}
            type="file"
            multiple
            hidden
            onChange={(event) => {
              add(pickedEntries(event.currentTarget.files));
              event.currentTarget.value = '';
            }}
          />
          <Space wrap>
            <Button
              type="primary"
              icon={<FileOutlined />}
              disabled={saving || reading}
              onClick={() => filesRef.current?.click()}
            >
              {translate('ui.select_file')}
            </Button>
            <Button
              icon={<FolderOutlined />}
              disabled={saving || reading}
              onClick={() => {
                directoriesRef.current?.setAttribute('webkitdirectory', '');
                directoriesRef.current?.click();
              }}
            >
              {translate('ui.select_folder')}
            </Button>
          </Space>
          <Typography.Paragraph type="secondary" style={{ marginTop: 12 }}>
            {translate('ui.you_can_drop_multiple_files_and_folders')}
            {resumeUploadThreshold / 1024 ** 2}
            {translate('ui.mib_and_above_can_re_select_the_file')}
          </Typography.Paragraph>
          {saving && <Progress percent={uploadProgress} size="small" />}
          {readError && (
            <Alert
              type="error"
              message={translate('ui.if_there_are_items_that_cannot_be_read')}
            />
          )}
          {!!uploadFailures.length && (
            <Alert
              type="warning"
              showIcon
              message={translate(
                'ui.item_upload_not_completed',
                uploadFailures.length,
              )}
              description={
                <ul className="file-upload-failures">
                  {uploadFailures.map(({ target, msg }) => (
                    <li key={target}>
                      <strong>{target}</strong> · {msg}
                    </li>
                  ))}
                </ul>
              }
            />
          )}
          {queue.length > 0 && (
            <>
              <Space wrap>
                <Typography.Text strong>
                  {translate('ui.selected')}
                  {queue.length}
                  {translate('ui.item')}
                </Typography.Text>
                <Button
                  type="link"
                  disabled={saving}
                  onClick={() => {
                    setQueue([]);
                    setUploadFailures([]);
                  }}
                >
                  {translate('ui.clear_queue')}
                </Button>
              </Space>
              <ul
                style={{
                  maxHeight: 176,
                  overflow: 'auto',
                  paddingInlineStart: 22,
                  overflowWrap: 'anywhere',
                }}
              >
                {queue.map((item) => (
                  <li key={item.path}>
                    {item.path}
                    {item.file ? '' : '/'}
                  </li>
                ))}
              </ul>
              <Checkbox
                checked={overwrite}
                disabled={saving}
                onChange={(event) => setOverwrite(event.target.checked)}
              >
                {translate('ui.overwrite_normal_file_with_the_same_name')}
              </Checkbox>
            </>
          )}
        </div>
      ) : (
        <Form
          form={form}
          className="file-remote-import-form"
          layout="horizontal"
          labelWrap
          initialValues={{ name: '', branch: '' }}
        >
          <Form.Item
            name="url"
            label={
              type === 'download'
                ? translate('ui.download_link')
                : translate('ui.warehouse_address')
            }
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_a_link_address'),
              },
            ]}
          >
            <Input
              placeholder={
                type === 'download'
                  ? 'https://example.com/file.zip'
                  : translate('ui.https_github_com_user_repo_git_or_git')
              }
              autoComplete="off"
            />
          </Form.Item>
          <Form.Item
            name="name"
            label={
              type === 'download'
                ? translate('ui.save_file_name')
                : translate('ui.save_directory_name')
            }
          >
            <Input
              placeholder={translate(
                'ui.leave_empty_and_automatically_name_according_to_the',
              )}
            />
          </Form.Item>
          {type === 'git' && (
            <Form.Item name="branch" label={translate('ui.branch')}>
              <Input
                placeholder={translate('ui.leave_empty_to_use_default_branch')}
              />
            </Form.Item>
          )}
          <Form.Item label={translate('ui.save_location')}>
            <Input value={path} readOnly />
          </Form.Item>
        </Form>
      )}
    </Modal>
  );
}
