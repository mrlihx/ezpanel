import { t as translate } from '../../i18n';
import { monitorLabel } from '../../i18n/monitor';
import { Descriptions, Modal, Typography } from 'antd';
import dayjs from 'dayjs';
import type { MonitorAccessLogItem } from '../../api/siteMonitor';
import { MONO_FONT } from '../../styles/tokens';
import { requestAddress } from '../../utils/requestAddress';
import { formatBytes, regionLabel } from './shared';

export default function RequestLogDetail({
  row,
  title = translate('ui.details_of_the_request'),
  wideOnDesktop = false,
  onClose,
}: {
  row: MonitorAccessLogItem | null;
  title?: string;
  wideOnDesktop?: boolean;
  onClose: () => void;
}) {
  const recordedText = (value: string) =>
    value ? (
      <Typography.Text
        copyable
        style={{ fontFamily: MONO_FONT, overflowWrap: 'anywhere' }}
      >
        {value}
      </Typography.Text>
    ) : (
      '—'
    );

  return (
    <Modal
      open={!!row}
      title={title}
      className={wideOnDesktop ? 'site-monitor-request-detail' : undefined}
      width={wideOnDesktop ? { xs: 720, lg: 920 } : 720}
      footer={null}
      onCancel={onClose}
    >
      {row && (
        <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
          <Descriptions.Item label={translate('ui.uri_address')} span="filled">
            {recordedText(requestAddress(row.host, row.uri, row.scheme))}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.request_time')}>
            {dayjs.unix(row.occurredAt).format('YYYY-MM-DD HH:mm:ss')}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.log_id')}>
            {row.id}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.domain_name')}>
            {row.host || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.site_id')}>
            {row.siteId || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.method_of_request_2')}>
            {row.method}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.agreements')}>
            {row.scheme || translate('ui.not_recorded')}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.response_status')}>
            {row.status}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.request_duration')}>
            {row.reqMs} ms
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.request_size')}>
            {formatBytes(row.bytesIn)}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.response_size')}>
            {formatBytes(row.bytesOut)}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.visitors_ip')}>
            {row.ip || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.connect_ip')}>
            {row.peerIP || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.place_of_origin')}>
            {[row.country, row.province, row.city]
              .filter(Boolean)
              .map(regionLabel)
              .join(' ') || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.operator')}>
            {regionLabel(row.isp) || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.client_type')}>
            {monitorLabel(row.clientType) || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.spider_type')}>
            {monitorLabel(row.spiderType) || '—'}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.count_on_browse')}>
            {row.isPv ? translate('ui.yes') : translate('ui.no')}
          </Descriptions.Item>
          <Descriptions.Item label={translate('ui.slow_request')}>
            {row.isSlow ? translate('ui.yes') : translate('ui.no')}
          </Descriptions.Item>
          <Descriptions.Item label="User-Agent" span="filled">
            {recordedText(row.ua)}
          </Descriptions.Item>
          <Descriptions.Item label="Referer" span="filled">
            {recordedText(row.referer)}
          </Descriptions.Item>
        </Descriptions>
      )}
    </Modal>
  );
}
