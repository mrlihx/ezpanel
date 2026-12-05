import { t, type MessageCode } from './index';

// 商店类别是目录中的筛选值，显示标签由语言包提供。
export const BASE_CATEGORIES = [
  '全部',
  '已安装',
  'AI/大模型',
  '建站/博客',
  '网盘/文件',
  '开发/运维',
  '效率/工具',
  '中间件',
  'DevOps',
  '邮局',
  '监控/安全',
];

const categoryCodes: Record<string, MessageCode> = {
  全部: 'ui.all_2',
  已安装: 'ui.installed',
  'AI/大模型': 'ui.ai_llms',
  '建站/博客': 'ui.websites_blogs',
  '网盘/文件': 'ui.cloud_storage_files',
  '开发/运维': 'ui.development_operations',
  '效率/工具': 'ui.productivity_tools',
  中间件: 'ui.middleware',
  DevOps: 'ui.devops',
  邮局: 'ui.mail',
  '监控/安全': 'ui.monitoring_security',
  已下架: 'ui.delisted',
};

export const categoryLabel = (value: string) =>
  Object.hasOwn(categoryCodes, value) ? t(categoryCodes[value]) : value;
