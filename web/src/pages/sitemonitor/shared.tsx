import { useQuery } from '@tanstack/react-query';
import { DatePicker, Segmented, Select, Space, Typography } from 'antd';
import dayjs from 'dayjs';
import { getMonitorSiteOptions } from '../../api/siteMonitor';

export const PROVINCE_ALIASES: Record<string, string> = {
  北京: '北京市',
  天津: '天津市',
  上海: '上海市',
  重庆: '重庆市',
  内蒙古: '内蒙古自治区',
  广西: '广西壮族自治区',
  西藏: '西藏自治区',
  宁夏: '宁夏回族自治区',
  新疆: '新疆维吾尔自治区',
  香港: '香港特别行政区',
  澳门: '澳门特别行政区',
  台湾: '台湾省',
};

export function toMapProvince(raw: string): string {
  const s = raw.trim();
  if (!s) return s;
  if (PROVINCE_ALIASES[s]) return PROVINCE_ALIASES[s];
  if (
    s.endsWith('省') ||
    s.endsWith('市') ||
    s.endsWith('自治区') ||
    s.endsWith('特别行政区')
  ) {
    return s;
  }
  return `${s}省`;
}

const COUNTRY_ZH_TO_EN: Record<string, string> = {
  中国: 'China',
  美国: 'United States of America',
  英国: 'United Kingdom',
  日本: 'Japan',
  韩国: 'South Korea',
  德国: 'Germany',
  法国: 'France',
  俄罗斯: 'Russia',
  加拿大: 'Canada',
  澳大利亚: 'Australia',
  新加坡: 'Singapore',
  印度: 'India',
  巴西: 'Brazil',
  荷兰: 'Netherlands',
  意大利: 'Italy',
  西班牙: 'Spain',
  瑞士: 'Switzerland',
  瑞典: 'Sweden',
  挪威: 'Norway',
  芬兰: 'Finland',
  丹麦: 'Denmark',
  波兰: 'Poland',
  乌克兰: 'Ukraine',
  土耳其: 'Turkey',
  泰国: 'Thailand',
  越南: 'Vietnam',
  马来西亚: 'Malaysia',
  印度尼西亚: 'Indonesia',
  菲律宾: 'Philippines',
  墨西哥: 'Mexico',
  阿根廷: 'Argentina',
  南非: 'South Africa',
  阿联酋: 'United Arab Emirates',
  沙特阿拉伯: 'Saudi Arabia',
  以色列: 'Israel',
  爱尔兰: 'Ireland',
  新西兰: 'New Zealand',
};

export function toMapCountry(raw: string): string {
  const s = raw.trim();
  return COUNTRY_ZH_TO_EN[s] ?? s;
}

const registeredMaps = new Set<'china' | 'world'>();
export async function loadAndRegisterMap(
  echartsInst: { registerMap: (name: string, geoJson: never) => void },
  scope: 'china' | 'world',
): Promise<void> {
  if (registeredMaps.has(scope)) return;
  const mod =
    scope === 'china'
      ? await import('./maps/china.json')
      : await import('./maps/world.json');
  echartsInst.registerMap(scope, (mod.default ?? mod) as never);
  registeredMaps.add(scope);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0.00 B';
  if (bytes >= 1024 * 1024 * 1024) {
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }
  if (bytes >= 1024) {
    return `${(bytes / 1024).toFixed(2)} KB`;
  }
  return `${Math.round(bytes)} B`;
}

export function formatTrafficRate(bytesPerSec: number): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0 B/s';
  if (bytesPerSec >= 1024 * 1024) {
    return `${(bytesPerSec / (1024 * 1024)).toFixed(2)} MB/s`;
  }
  if (bytesPerSec >= 1024) {
    return `${(bytesPerSec / 1024).toFixed(1)} KB/s`;
  }
  return `${Math.round(bytesPerSec)} B/s`;
}

export function SiteSelect({
  value = '',
  onChange,
  includeAll = true,
  showLabel = true,
}: {
  value?: string;
  onChange?: (v: string) => void;
  includeAll?: boolean;
  showLabel?: boolean;
}) {
  const { data } = useQuery({
    queryKey: ['monitor-site-options'],
    queryFn: getMonitorSiteOptions,
    staleTime: 30000,
  });
  const options = [
    ...(includeAll ? [{ value: '', label: '全部网站' }] : []),
    ...(data ?? []).map((s) => ({
      value: s.siteId,
      label: s.name || s.domains || s.siteId,
    })),
  ];
  return (
    <Space size={6}>
      {showLabel && <Typography.Text type="secondary">网站：</Typography.Text>}
      <Select
        value={value}
        onChange={onChange}
        style={{ width: 200 }}
        options={options}
        showSearch
        optionFilterProp="label"
      />
    </Space>
  );
}

export function QuickRangeBar({
  range,
  onRangeChange,
  dateValue,
  onDateChange,
}: {
  range: string;
  onRangeChange: (r: string) => void;
  dateValue?: string;
  onDateChange?: (d: string) => void;
}) {
  return (
    <Space size={8} wrap>
      <Segmented
        value={dateValue ? '' : range}
        onChange={(v) => {
          if (onDateChange) onDateChange('');
          onRangeChange(String(v));
        }}
        options={[
          { label: '今日', value: 'today' },
          { label: '昨日', value: 'yesterday' },
          { label: '近7天', value: '7d' },
          { label: '近30天', value: '30d' },
        ]}
      />
      {onDateChange && (
        <DatePicker
          value={dateValue ? dayjs(dateValue) : null}
          onChange={(d) => onDateChange(d ? d.format('YYYY-MM-DD') : '')}
          placeholder="指定日期"
        />
      )}
    </Space>
  );
}
