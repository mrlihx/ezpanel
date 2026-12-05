import { t as translate } from '../../i18n';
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
  ok: { color: 'success', text: translate('ui.normal') },
  warn: { color: 'warning', text: translate('ui.warning') },
  error: { color: 'error', text: translate('ui.unusual') },
};

export default function SiteDiagnoseModal({ site, onClose }: Props) {
  const query = useQuery({
    queryKey: ['website-diagnose', site.id],
    queryFn: () => diagnoseWebsite(site.id),
    staleTime: 0,
  });

  return (
    <Modal
      title={translate('ui.pre_line_medical_check_ups', site.name)}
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
            {translate('ui.retest')}
          </Button>
          <Button type="primary" onClick={onClose}>
            {translate('ui.close_2')}
          </Button>
        </Space>
      }
    >
      {query.isPending ? (
        <div style={{ textAlign: 'center', padding: SPACING.xl }}>
          <Spin
            tip={translate('ui.checking_dns_ports_tls_and_the_http_response')}
          />
        </div>
      ) : query.isError ? (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error
              ? query.error.message
              : translate('ui.medical_examination_failed')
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
