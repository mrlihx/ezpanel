import { t as translate } from '../i18n';
import { useState } from 'react';
import { AutoComplete, Input, type AutoCompleteProps } from 'antd';
import { ChevronDown } from 'lucide-react';

export const DEFAULT_CLIENT_IP_HEADER = 'X-Forwarded-For';

const headers = [
  { value: DEFAULT_CLIENT_IP_HEADER },
  { value: 'X-Real-IP' },
  { value: 'X-Forwarded' },
  { value: 'Forwarded-For' },
  { value: 'Forwarded' },
  { value: 'True-Client-IP' },
  { value: 'Client-IP' },
  { value: 'Ali-CDN-Real-IP', label: translate('ui.ali_cdn_real_ip_ariyun') },
  {
    value: 'EO-Connecting-IP',
    label: translate('ui.eo_connecting_ip_temporary_cloud_edgeone'),
  },
  { value: 'CDN-Src-IP' },
  { value: 'CDN-Real-IP' },
  { value: 'CF-Connecting-IP', label: 'CF-Connecting-IP（Cloudflare）' },
  { value: 'CF-Connecting-IPv6', label: 'CF-Connecting-IPv6（Cloudflare）' },
  { value: 'Fastly-Client-IP', label: 'Fastly-Client-IP（Fastly）' },
  {
    value: 'CloudFront-Viewer-Address',
    label: 'CloudFront-Viewer-Address（AWS）',
  },
  { value: 'X-Azure-ClientIP', label: 'X-Azure-ClientIP（Azure Front Door）' },
  { value: 'X-Azure-SocketIP', label: 'X-Azure-SocketIP（Azure Front Door）' },
  { value: 'X-Client-IP' },
  { value: 'X-Originating-IP' },
  { value: 'X-Cluster-Client-IP' },
  { value: 'WL-Proxy-Client-IP' },
  { value: 'Proxy-Client-IP' },
];

export default function ClientIPHeaderSelect(
  props: Pick<
    AutoCompleteProps<string>,
    'disabled' | 'id' | 'onChange' | 'placeholder' | 'value'
  >,
) {
  const [search, setSearch] = useState('');

  return (
    <AutoComplete<string>
      {...props}
      allowClear
      suffixIcon={<ChevronDown size={14} />}
      options={headers}
      onSearch={setSearch}
      onOpenChange={(open) => {
        if (!open) setSearch('');
      }}
      filterOption={(_, option) =>
        String(option?.label ?? option?.value)
          .toLowerCase()
          .includes(search.trim().toLowerCase())
      }
    >
      <Input maxLength={64} />
    </AutoComplete>
  );
}
