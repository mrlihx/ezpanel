import englishMessages from '../../i18n/en.json';
import { t as translate } from '../../i18n';
import { useQuery } from '@tanstack/react-query';
import { DatePicker, Segmented, Select, Space, Typography } from 'antd';
import dayjs from 'dayjs';
import { getMonitorSiteOptions } from '../../api/siteMonitor';
import { monitorRegion } from '../../i18n/monitor';

export const PROVINCE_ALIASES: Record<string, string> = {
  北京: translate('ui.beijing'),
  天津: translate('ui.tianjin_city'),
  上海: translate('ui.shanghai_city'),
  重庆: translate('ui.chongqing'),
  内蒙古: translate('ui.inner_mongolia_autonomous_region'),
  广西: translate('ui.guangxi_magnificent_autonomous_region'),
  西藏: translate('ui.tibet_autonomous_region'),
  宁夏: translate('ui.autonomous_region_of_ningxia'),
  新疆: translate('ui.xinjiang_uighur_autonomous_region'),
  香港: translate('ui.hong_kong_sar'),
  澳门: translate('ui.macao_special_administrative_region'),
  台湾: translate('ui.taiwan_province'),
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
  return translate('ui.province', s);
}

const countryCodes = {
  中国: 'monitor.country.cn',
  美国: 'monitor.country.us',
  英国: 'monitor.country.gb',
  日本: 'monitor.country.jp',
  韩国: 'monitor.country.kr',
  德国: 'monitor.country.de',
  法国: 'monitor.country.fr',
  俄罗斯: 'monitor.country.ru',
  加拿大: 'monitor.country.ca',
  澳大利亚: 'monitor.country.au',
  新加坡: 'monitor.country.sg',
  印度: 'monitor.country.in',
  巴西: 'monitor.country.br',
  荷兰: 'monitor.country.nl',
  意大利: 'monitor.country.it',
  西班牙: 'monitor.country.es',
  瑞士: 'monitor.country.ch',
  瑞典: 'monitor.country.se',
  挪威: 'monitor.country.no',
  芬兰: 'monitor.country.fi',
  丹麦: 'monitor.country.dk',
  波兰: 'monitor.country.pl',
  乌克兰: 'monitor.country.ua',
  土耳其: 'monitor.country.tr',
  泰国: 'monitor.country.th',
  越南: 'monitor.country.vn',
  马来西亚: 'monitor.country.my',
  印度尼西亚: 'monitor.country.id',
  菲律宾: 'monitor.country.ph',
  墨西哥: 'monitor.country.mx',
  阿根廷: 'monitor.country.ar',
  南非: 'monitor.country.za',
  阿联酋: 'monitor.country.ae',
  沙特阿拉伯: 'monitor.country.sa',
  以色列: 'monitor.country.il',
  爱尔兰: 'monitor.country.ie',
  新西兰: 'monitor.country.nz',
} as const;

const countryMapNames = Object.fromEntries(
  Object.entries(countryCodes).map(([alias, code]) => [
    alias,
    englishMessages[code],
  ]),
);

export function toMapCountry(raw: string): string {
  const s = raw.trim();
  return countryMapNames[s] ?? s;
}

export function regionLabel(value: string): string {
  return monitorRegion(value, countryMapNames);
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
    ...(includeAll ? [{ value: '', label: translate('ui.all_websites') }] : []),
    ...(data ?? []).map((s) => ({
      value: s.siteId,
      label: s.name || s.domains || s.siteId,
    })),
  ];
  return (
    <Space size={6}>
      {showLabel && (
        <Typography.Text type="secondary">
          {translate('ui.website')}
        </Typography.Text>
      )}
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
          { label: translate('ui.today'), value: 'today' },
          { label: translate('ui.yesterday'), value: 'yesterday' },
          { label: translate('ui.almost_seven_days'), value: '7d' },
          { label: translate('ui.almost_30_days'), value: '30d' },
        ]}
      />
      {onDateChange && (
        <DatePicker
          value={dateValue ? dayjs(dateValue) : null}
          onChange={(d) => onDateChange(d ? d.format('YYYY-MM-DD') : '')}
          placeholder={translate('ui.specific_date')}
        />
      )}
    </Space>
  );
}
