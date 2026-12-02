import { Alert, Button, List, Modal, Space, Spin, Tag, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { RotateCw } from 'lucide-react';
import {
  diagnoseWebsite,
  type DiagnoseItem,
  type Website,
} from '../../api/website';
import { SPACING } from '../../styles/tokens';

type Props = {
  site: Website;
  onClose: () => void;
};

const statusConfig: Record<
  DiagnoseItem['status'],
  { color: string; text: string }
> = {
  ok: { color: 'success', text: '正常' },
  warn: { color: 'warning', text: '警告' },
  error: { color: 'error', text: '异常' },
};

export default function SiteDiagnoseModal({ site, onClose }: Props) {
  const query = useQuery({
    queryKey: ['website-diagnose', site.id],
    queryFn: () => diagnoseWebsite(site.id),
    staleTime: 0,
  });

  return (
    <Modal
      title={`上线前体检 — ${site.name}`}
      open
      centered
      width={620}
      onCancel={onClose}
      footer={
        <Space>
          <Button
            icon={<RotateCw size={14} />}
            loading={query.isFetching}
            onClick={() => void query.refetch()}
          >
            重新检测
          </Button>
          <Button type="primary" onClick={onClose}>
            关闭
          </Button>
        </Space>
      }
    >
      {query.isPending ? (
        <div style={{ textAlign: 'center', padding: SPACING.xl }}>
          <Spin tip="正在检测 DNS、端口、SSL 与 HTTP 响应..." />
        </div>
      ) : query.isError ? (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error ? query.error.message : '体检失败'
          }
        />
      ) : (
        <List
          itemLayout="horizontal"
          dataSource={query.data.checks}
          renderItem={(item) => {
            const meta = statusConfig[item.status] ?? statusConfig.warn;
            return (
              <List.Item>
                <List.Item.Meta
                  title={
                    <Space size={SPACING.sm}>
                      <Tag color={meta.color}>{meta.text}</Tag>
                      <Typography.Text strong>{item.name}</Typography.Text>
                    </Space>
                  }
                  description={
                    <Typography.Text type="secondary">
                      {item.detail}
                    </Typography.Text>
                  }
                />
              </List.Item>
            );
          }}
        />
      )}
    </Modal>
  );
}
