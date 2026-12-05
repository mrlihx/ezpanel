import { t as translate } from '../../i18n';
import { useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Input,
  List,
  Space,
  Tooltip,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  ArrowUp,
  Download,
  File as FileIcon,
  Folder,
  RotateCw,
  Upload,
  X,
} from 'lucide-react';
import { downloadFile, files, type FileEntry } from '../../api/file';
import { formatSize } from '../../utils/format';

export default function SftpSidebar({
  initialPath = '/root',
  onClose,
}: {
  initialPath?: string;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const [path, setPath] = useState(initialPath || '/');
  const [pathInput, setPathInput] = useState(initialPath || '/');
  const [uploading, setUploading] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const listQuery = useQuery({
    queryKey: ['terminal-sftp', path],
    queryFn: ({ signal }) =>
      files<{ list: FileEntry[]; total: number; path: string }>('/list', {
        params: { path, page: 1, pageSize: 200, sort: 'name', order: 'asc' },
        signal,
      }),
    retry: false,
    refetchOnWindowFocus: false,
  });

  const navigate = (nextPath: string) => {
    const clean = nextPath.trim() || '/';
    setPath(clean);
    setPathInput(clean);
  };

  const goParent = () => {
    if (path === '/') return;
    const parts = path.split('/').filter(Boolean);
    navigate(parts.length <= 1 ? '/' : '/' + parts.slice(0, -1).join('/'));
  };

  const handleUpload = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    setUploading(true);
    try {
      const formData = new FormData();
      formData.append('dir', path);
      formData.append('overwrite', 'true');
      Array.from(fileList).forEach((f) => {
        formData.append('files', f);
        formData.append('paths', f.name);
      });
      await files('/upload', { method: 'POST', data: formData });
      message.success(
        translate('ui.uploaded_file_to_be_delivered', fileList.length, path),
      );
      void listQuery.refetch();
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : translate('ui.upload_failed'),
      );
    } finally {
      setUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  const entries = listQuery.data?.list ?? [];

  return (
    <aside
      style={{
        width: 320,
        minWidth: 260,
        maxWidth: '40vw',
        display: 'flex',
        flexDirection: 'column',
        border: '1px solid rgba(128,128,128,0.22)',
        borderRadius: 12,
        padding: 10,
        gap: 8,
        minHeight: 0,
        overflow: 'hidden',
        background: 'var(--ant-color-bg-container, #fff)',
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 6,
        }}
      >
        <Typography.Text strong>{translate('ui.sftp_file')}</Typography.Text>
        <Space size={4}>
          <Tooltip title={translate('ui.upload_file_to_current_directory')}>
            <Button
              size="small"
              icon={<Upload size={13} />}
              loading={uploading}
              onClick={() => fileInputRef.current?.click()}
            >
              {translate('ui.upload_2')}
            </Button>
          </Tooltip>
          <Button
            size="small"
            icon={<RotateCw size={13} />}
            loading={listQuery.isFetching}
            onClick={() => void listQuery.refetch()}
          />
          <Button
            size="small"
            type="text"
            icon={<X size={14} />}
            onClick={onClose}
          />
        </Space>
        <input
          ref={fileInputRef}
          type="file"
          multiple
          style={{ display: 'none' }}
          onChange={(e) => void handleUpload(e.target.files)}
        />
      </div>

      <Space.Compact style={{ width: '100%' }} size="small">
        <Button
          size="small"
          icon={<ArrowUp size={13} />}
          disabled={path === '/'}
          onClick={goParent}
        />
        <Input
          size="small"
          value={pathInput}
          onChange={(e) => setPathInput(e.target.value)}
          onPressEnter={() => navigate(pathInput)}
          placeholder="/root"
        />
      </Space.Compact>

      {listQuery.error && (
        <Alert type="error" showIcon message={listQuery.error.message} />
      )}

      <div style={{ flex: 1, minHeight: 0, overflowY: 'auto' }}>
        <List<FileEntry>
          size="small"
          loading={listQuery.isFetching}
          dataSource={entries}
          locale={{ emptyText: translate('ui.directory_is_empty') }}
          renderItem={(entry) => (
            <List.Item
              style={{ padding: '6px 4px' }}
              actions={
                entry.isDir || entry.linkIsDir
                  ? undefined
                  : [
                      <Tooltip key="dl" title={translate('ui.download_file')}>
                        <Button
                          size="small"
                          type="text"
                          icon={<Download size={13} />}
                          onClick={() => void downloadFile(entry.path)}
                        />
                      </Tooltip>,
                    ]
              }
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 6,
                  minWidth: 0,
                  flex: 1,
                  cursor:
                    entry.isDir || entry.linkIsDir ? 'pointer' : 'default',
                }}
                onClick={() => {
                  if (entry.isDir || entry.linkIsDir) navigate(entry.path);
                }}
              >
                {entry.isDir || entry.linkIsDir ? (
                  <Folder size={14} color="#faad14" style={{ flexShrink: 0 }} />
                ) : (
                  <FileIcon
                    size={14}
                    color="#8c8c8c"
                    style={{ flexShrink: 0 }}
                  />
                )}
                <div style={{ minWidth: 0, flex: 1 }}>
                  <Typography.Text
                    ellipsis={{ tooltip: entry.name }}
                    style={{ display: 'block', fontSize: 13 }}
                  >
                    {entry.name}
                  </Typography.Text>
                  {!entry.isDir && entry.size !== null && (
                    <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                      {formatSize(entry.size)}
                    </Typography.Text>
                  )}
                </div>
              </div>
            </List.Item>
          )}
        />
      </div>
    </aside>
  );
}
