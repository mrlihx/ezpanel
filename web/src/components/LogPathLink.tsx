import { FolderOpenOutlined } from '@ant-design/icons';
import { Space, Tooltip, Typography } from 'antd';
import { useNavigate } from 'react-router-dom';
import { t as translate } from '../i18n';
import { formatSize } from '../utils/format';
import { withNodeRoute } from '../utils/nodeUrl';

export default function LogPathLink({
  path,
  size,
  onNavigate,
}: {
  path?: string;
  size?: number;
  onNavigate?: () => void;
}) {
  const navigate = useNavigate();
  if (!path) return null;
  const isFilePath = path.startsWith('/');
  const lastSlash = isFilePath ? path.lastIndexOf('/') : -1;
  const dir = isFilePath ? path.slice(0, lastSlash) || '/' : '';
  const fileName = isFilePath ? path.slice(lastSlash + 1) : '';
  const target = isFilePath
    ? withNodeRoute(
        `/files?path=${encodeURIComponent(dir)}${fileName ? `&focus=${encodeURIComponent(fileName)}` : ''}`,
      )
    : '';

  return (
    <Space size={6} wrap style={{ alignItems: 'center' }}>
      <Typography.Text type="secondary">
        {translate('ui.log_path')}:
      </Typography.Text>
      {isFilePath ? (
        <Tooltip title={translate('ui.click_to_open_in_file_manager')}>
          <Typography.Link
            href={target}
            code
            copyable={{ text: path }}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
              e.preventDefault();
              onNavigate?.();
              navigate(target);
            }}
            style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}
          >
            <FolderOpenOutlined />
            <span>{path}</span>
          </Typography.Link>
        </Tooltip>
      ) : (
        <Typography.Text type="secondary">{path}</Typography.Text>
      )}
      {typeof size === 'number' && size > 0 && (
        <Typography.Text type="secondary">· {formatSize(size)}</Typography.Text>
      )}
    </Space>
  );
}
