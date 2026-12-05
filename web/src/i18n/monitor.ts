import { language, t, type MessageCode } from './index';

const typeLabels: Record<string, MessageCode> = {
  百度: 'monitor.kind.baidu',
  谷歌: 'monitor.kind.google',
  头条: 'monitor.kind.bytespider',
  必应: 'monitor.kind.bing',
  搜狗: 'monitor.kind.sogou',
  神马: 'monitor.kind.shenma',
  假蜘蛛: 'monitor.kind.spoofed_crawler',
  蜘蛛: 'monitor.kind.crawler',
  机器: 'monitor.kind.bot',
  扫描器: 'monitor.kind.scanner',
  微信: 'monitor.kind.wechat',
  遨游: 'monitor.kind.maxthon',
  猎豹: 'monitor.kind.liebao',
  直接访问: 'monitor.kind.direct_access',
  未知: 'monitor.kind.unknown',
};
const regionLabels: Record<string, MessageCode> = {
  北京: 'monitor.region.beijing',
  天津: 'monitor.region.tianjin',
  上海: 'monitor.region.shanghai',
  重庆: 'monitor.region.chongqing',
  河北: 'monitor.region.hebei',
  山西: 'monitor.region.shanxi',
  内蒙古: 'monitor.region.inner_mongolia',
  辽宁: 'monitor.region.liaoning',
  吉林: 'monitor.region.jilin',
  黑龙江: 'monitor.region.heilongjiang',
  江苏: 'monitor.region.jiangsu',
  浙江: 'monitor.region.zhejiang',
  安徽: 'monitor.region.anhui',
  福建: 'monitor.region.fujian',
  江西: 'monitor.region.jiangxi',
  山东: 'monitor.region.shandong',
  河南: 'monitor.region.henan',
  湖北: 'monitor.region.hubei',
  湖南: 'monitor.region.hunan',
  广东: 'monitor.region.guangdong',
  广西: 'monitor.region.guangxi',
  海南: 'monitor.region.hainan',
  四川: 'monitor.region.sichuan',
  贵州: 'monitor.region.guizhou',
  云南: 'monitor.region.yunnan',
  西藏: 'monitor.region.tibet',
  陕西: 'monitor.region.shaanxi',
  甘肃: 'monitor.region.gansu',
  青海: 'monitor.region.qinghai',
  宁夏: 'monitor.region.ningxia',
  新疆: 'monitor.region.xinjiang',
  台湾: 'monitor.region.taiwan',
  香港: 'monitor.region.hong_kong',
  澳门: 'monitor.region.macao',
  中国电信: 'monitor.region.china_telecom',
  中国联通: 'monitor.region.china_unicom',
  中国移动: 'monitor.region.china_mobile',
  中国广电: 'monitor.region.china_broadnet',
  教育网: 'monitor.region.cernet',
  内网: 'monitor.region.private_network',
  局域网: 'monitor.region.private_network_2',
  本地: 'monitor.region.local',
  未知: 'monitor.region.unknown',
};

// 统计键与 API、历史日志一致，英文仅用于界面显示。
export const spiderTypes = [
  '百度',
  '谷歌',
  '头条',
  '必应',
  '360',
  '搜狗',
  '神马',
  'Yandex',
  '假蜘蛛',
];

export const clientTypes = [
  'Safari',
  'Chrome',
  'Firefox',
  'Opera',
  'IE',
  'Edge',
  '蜘蛛',
  '机器',
  '扫描器',
  'QQ',
  '微信',
  '遨游',
  '搜狗',
  '360',
  '猎豹',
  'UC',
];

export function monitorLabel(value: string): string {
  return language === 'en' && Object.hasOwn(typeLabels, value)
    ? t(typeLabels[value])
    : value;
}

export function monitorRegion(
  value: string,
  countries: Record<string, string>,
): string {
  if (language !== 'en' || !value) return value;
  return value
    .split(/(\s+)/)
    .map((part) => {
      const name = part.replace(
        /(?:特别行政区|壮族自治区|回族自治区|维吾尔自治区|自治区|省|市)$/,
        '',
      );
      if (Object.hasOwn(regionLabels, name)) return t(regionLabels[name]);
      return Object.hasOwn(countries, part) ? countries[part] : part;
    })
    .join('');
}
