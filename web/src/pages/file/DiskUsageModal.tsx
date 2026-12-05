import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Breadcrumb,
  Button,
  Modal,
  Progress,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { ArrowUp, File as FileIcon, Folder, RotateCw } from 'lucide-react';
import { getDiskUsage, type DiskUsageItem } from '../../api/file';
import { formatSize } from '../../utils/format';

export default function DiskUsageModal({
  open,
  initialPath,
  onClose,
  onNavigate,
}: {
  open: boolean;
  initialPath: string;
  onClose: () => void;
  onNavigate?: (path: string) => void;
}) {
  const [currentPath, setCurrentPath] = useState(initialPath);

  const query = useQuery({
    queryKey: ['file-disk-usage', currentPath],
    enabled: open && Boolean(currentPath),
    queryFn: ({ signal }) => getDiskUsage(currentPath, signal),
    retry: false,
    refetchOnWindowFocus: false,
  });

  const segments = currentPath.split('/').filter(Boolean);
  const parentPath =
    segments.length <= 1 ? '/' : '/' + segments.slice(0, -1).join('/');

  const breadcrumbItems = [
    {
      title: (
        <a
          onClick={(e) => {
            e.preventDefault();
            setCurrentPath('/');
          }}
        >
          {translate('ui.root_directory')}
        </a>
      ),
    },
    ...segments.map((seg, idx) => {
      const target = '/' + segments.slice(0, idx + 1).join('/');
      return {
        title:
          idx === segments.length - 1 ? (
            <span>{seg}</span>
          ) : (
            <a
              onClick={(e) => {
                e.preventDefault();
                setCurrentPath(target);
              }}
            >
              {seg}
            </a>
          ),
      };
    }),
  ];

  return (
    <Modal
      open={open}
      title={translate('ui.directory_space_occupancy_analysis')}
      width={780}
      onCancel={onClose}
      footer={[
        ...(onNavigate
          ? [
              <Button
                key="goto"
                onClick={() => {
                  onNavigate(currentPath);
                  onClose();
                }}
              >
                {translate('ui.open_this_directory_in_file_manager')}
              </Button>,
            ]
          : []),
        <Button key="close" type="primary" onClick={onClose}>
          {translate('ui.close_2')}
        </Button>,
      ]}
    >
      <Space direction="vertical" style={{ width: '100%' }} size={12}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 8,
          }}
        >
          <Space size={8} wrap>
            <Button
              size="small"
              icon={<ArrowUp size={14} />}
              disabled={currentPath === '/'}
              onClick={() => setCurrentPath(parentPath)}
            >
              {translate('ui.upper')}
            </Button>
            <Breadcrumb items={breadcrumbItems} />
          </Space>
          <Space size={8}>
            <Typography.Text strong>
              {translate('ui.total_occupation')}
              {formatSize(query.data?.totalSize ?? 0)}
            </Typography.Text>
            <Button
              size="small"
              icon={<RotateCw size={14} />}
              loading={query.isFetching}
              onClick={() => void query.refetch()}
            >
              {translate('ui.rescan')}
            </Button>
          </Space>
        </div>

        {query.data?.truncated && (
          <Alert
            type="warning"
            showIcon
            message={translate(
              'ui.the_directory_level_is_deeper_or_the_number',
            )}
          />
        )}
        {query.error && (
          <Alert type="error" showIcon message={query.error.message} />
        )}

        <Table<DiskUsageItem>
          size="small"
          rowKey="path"
          loading={query.isLoading}
          dataSource={query.data?.items ?? []}
          pagination={{ pageSize: 15, showSizeChanger: false }}
          scroll={{ y: 420 }}
          columns={[
            {
              title: translate('ui.name'),
              dataIndex: 'name',
              ellipsis: true,
              render: (name: string, row) => (
                <Space size={6}>
                  {row.isDir ? (
                    <Folder size={15} color="#faad14" />
                  ) : (
                    <FileIcon size={15} color="#8c8c8c" />
                  )}
                  {row.isDir ? (
                    <a
                      onClick={(e) => {
                        e.preventDefault();
                        setCurrentPath(row.path);
                      }}
                    >
                      {name}
                    </a>
                  ) : (
                    <span>{name}</span>
                  )}
                  {row.isDir && <Tag>{translate('ui.contents_2')}</Tag>}
                </Space>
              ),
            },
            {
              title: translate('ui.occupancy_ratio'),
              dataIndex: 'percent',
              width: 220,
              render: (percent: number) => (
                <Progress
                  percent={Math.min(100, Math.max(0, percent))}
                  size="small"
                  format={(p) => `${(p ?? 0).toFixed(1)}%`}
                />
              ),
            },
            {
              title: translate('ui.size'),
              dataIndex: 'size',
              width: 110,
              align: 'right',
              render: (size: number) => (
                <Typography.Text>{formatSize(size)}</Typography.Text>
              ),
            },
          ]}
        />
      </Space>
    </Modal>
  );
}
