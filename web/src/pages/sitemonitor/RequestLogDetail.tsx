import { Descriptions, Modal, Typography } from 'antd';
import dayjs from 'dayjs';
import type { MonitorAccessLogItem } from '../../api/siteMonitor';
import { MONO_FONT } from '../../styles/tokens';
import { requestAddress } from '../../utils/requestAddress';
import { formatBytes } from './shared';

export default function RequestLogDetail({
  row,
  title = '请求详情',
  onClose,
}: {
  row: MonitorAccessLogItem | null;
  title?: string;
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
      width={720}
      footer={null}
      onCancel={onClose}
    >
      {row && (
        <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
          <Descriptions.Item label="URI 地址" span="filled">
            {recordedText(requestAddress(row.host, row.uri, row.scheme))}
          </Descriptions.Item>
          <Descriptions.Item label="请求时间">
            {dayjs.unix(row.occurredAt).format('YYYY-MM-DD HH:mm:ss')}
          </Descriptions.Item>
          <Descriptions.Item label="日志 ID">{row.id}</Descriptions.Item>
          <Descriptions.Item label="域名">{row.host || '—'}</Descriptions.Item>
          <Descriptions.Item label="站点 ID">
            {row.siteId || '—'}
          </Descriptions.Item>
          <Descriptions.Item label="请求方法">{row.method}</Descriptions.Item>
          <Descriptions.Item label="协议">
            {row.scheme || '未记录'}
          </Descriptions.Item>
          <Descriptions.Item label="响应状态">{row.status}</Descriptions.Item>
          <Descriptions.Item label="请求耗时">{row.reqMs} ms</Descriptions.Item>
          <Descriptions.Item label="请求大小">
            {formatBytes(row.bytesIn)}
          </Descriptions.Item>
          <Descriptions.Item label="响应大小">
            {formatBytes(row.bytesOut)}
          </Descriptions.Item>
          <Descriptions.Item label="访客 IP">{row.ip || '—'}</Descriptions.Item>
          <Descriptions.Item label="连接 IP">
            {row.peerIP || '—'}
          </Descriptions.Item>
          <Descriptions.Item label="归属地">
            {[row.country, row.province, row.city].filter(Boolean).join(' ') ||
              '—'}
          </Descriptions.Item>
          <Descriptions.Item label="运营商">{row.isp || '—'}</Descriptions.Item>
          <Descriptions.Item label="客户端类型">
            {row.clientType || '—'}
          </Descriptions.Item>
          <Descriptions.Item label="蜘蛛类型">
            {row.spiderType || '—'}
          </Descriptions.Item>
          <Descriptions.Item label="计入浏览量">
            {row.isPv ? '是' : '否'}
          </Descriptions.Item>
          <Descriptions.Item label="慢请求">
            {row.isSlow ? '是' : '否'}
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
