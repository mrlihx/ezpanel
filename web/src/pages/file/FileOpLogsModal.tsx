import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Input,
  Modal,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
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
      title={translate('ui.file_operations_records')}
      width={860}
      onCancel={onClose}
      footer={[
        <Button key="close" type="primary" onClick={onClose}>
          {translate('ui.close_2')}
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
          placeholder={translate('ui.search_operation_log_path_or_ip')}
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
          {translate('ui.refresh_2')}
        </Button>
      </div>
      {logsQuery.data?.warning && (
        <Alert type="warning" showIcon message={logsQuery.data.warning} />
      )}
      <Table<FileOpLog>
        size="small"
        rowKey={(row) => `${row.id}-${row.createdAt}`}
        loading={logsQuery.isLoading}
        dataSource={logsQuery.data?.list ?? []}
        locale={{
          emptyText: translate('ui.there_is_no_record_of_the_operation'),
        }}
        scroll={{ y: 420 }}
        pagination={{
          current: page,
          pageSize: size,
          total: logsQuery.data?.total ?? 0,
          showSizeChanger: true,
          pageSizeOptions: [20, 50, 100],
          showTotal: (total) => translate('ui.entries', total),
          onChange: (nextPage, nextSize) => {
            setPage(nextPage);
            setSize(nextSize);
          },
        }}
        columns={[
          {
            title: translate('ui.operation_time'),
            dataIndex: 'createdAt',
            width: 168,
            render: (value: string) => (
              <Typography.Text type="secondary">
                {formatTime(value)}
              </Typography.Text>
            ),
          },
          {
            title: translate('ui.operation_ip_place'),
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
            title: translate('ui.audit_logs_2'),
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
                      {row.errorMsg || translate('ui.failed')}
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
