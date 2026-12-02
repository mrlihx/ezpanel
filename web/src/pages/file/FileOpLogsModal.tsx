import { useState } from 'react';
import { Button, Input, Modal, Space, Table, Tag, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { RotateCw } from 'lucide-react';
import { listFileOpLogs, type FileOpLog } from '../../api/file';
import { formatTime } from '../../utils/format';

function formatLogMessage(row: FileOpLog): string {
  const raw = (row.target || '').trim();
  if (!raw) return row.action || '—';
  const idx = raw.indexOf('\n');
  if (idx >= 0) {
    const detail = raw.slice(idx + 1).trim();
    if (detail) return detail;
  }
  return raw;
}

export default function FileOpLogsModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [inputKeyword, setInputKeyword] = useState('');
  const [keyword, setKeyword] = useState('');

  const logsQuery = useQuery({
    queryKey: ['file-oplogs', page, size, keyword],
    enabled: open,
    queryFn: () =>
      listFileOpLogs({ page, size, keyword: keyword || undefined }),
    refetchOnWindowFocus: false,
  });

  return (
    <Modal
      open={open}
      title="文件操作记录"
      width={860}
      onCancel={onClose}
      footer={[
        <Button key="close" type="primary" onClick={onClose}>
          关闭
        </Button>,
      ]}
      destroyOnClose
    >
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: 12,
          marginTop: 12,
          marginBottom: 12,
        }}
      >
        <Input.Search
          style={{ maxWidth: 320 }}
          placeholder="搜索操作日志、路径或 IP"
          value={inputKeyword}
          allowClear
          onChange={(event) => {
            const val = event.target.value;
            setInputKeyword(val);
            if (!val) {
              setKeyword('');
              setPage(1);
            }
          }}
          onSearch={(val) => {
            setKeyword(val.trim());
            setPage(1);
          }}
        />
        <Button
          icon={<RotateCw size={14} strokeWidth={1.9} />}
          loading={logsQuery.isFetching}
          onClick={() => void logsQuery.refetch()}
        >
          刷新
        </Button>
      </div>
      <Table<FileOpLog>
        size="small"
        rowKey={(row) => `${row.id}-${row.createdAt}`}
        loading={logsQuery.isFetching}
        dataSource={logsQuery.data?.list ?? []}
        locale={{ emptyText: '暂无文件操作记录' }}
        scroll={{ y: 420 }}
        pagination={{
          current: page,
          pageSize: size,
          total: logsQuery.data?.total ?? 0,
          showSizeChanger: true,
          pageSizeOptions: [20, 50, 100],
          showTotal: (total) => `共 ${total} 条`,
          onChange: (nextPage, nextSize) => {
            setPage(nextPage);
            setSize(nextSize);
          },
        }}
        columns={[
          {
            title: '操作时间',
            dataIndex: 'createdAt',
            width: 168,
            render: (value: string) => (
              <Typography.Text type="secondary">
                {formatTime(value)}
              </Typography.Text>
            ),
          },
          {
            title: '操作 IP / 归属地',
            dataIndex: 'ip',
            width: 210,
            ellipsis: true,
            render: (ip: string, row) => {
              const display = ip
                ? row.location
                  ? `${ip} (${row.location})`
                  : ip
                : '—';
              return (
                <Typography.Text title={display}>{display}</Typography.Text>
              );
            },
          },
          {
            title: '操作日志',
            dataIndex: 'target',
            render: (_: string, row) => {
              const text = formatLogMessage(row);
              return (
                <Space size={6} wrap>
                  <Typography.Text style={{ wordBreak: 'break-all' }}>
                    {text}
                  </Typography.Text>
                  {!row.success && (
                    <Tag color="error" style={{ margin: 0 }}>
                      {row.errorMsg || '失败'}
                    </Tag>
                  )}
                </Space>
              );
            },
          },
        ]}
      />
    </Modal>
  );
}
