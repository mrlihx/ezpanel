import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Col,
  Divider,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Select,
  Skeleton,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  theme,
} from 'antd';
import {
  Bug,
  Download,
  FileWarning,
  Globe,
  Plus,
  RefreshCw,
  RotateCcw,
  Settings,
  Shield,
  ShieldAlert,
  Upload,
  Zap,
} from 'lucide-react';
import {
  exportWAFConfig,
  getWAFConfig,
  getWAFSiteConfig,
  importWAFConfig,
  listWAFAlertChannels,
  resetWAFConfig,
  saveWAFConfig,
  saveWAFSiteCDN,
  saveWAFSiteConfig,
  simulateWAFAttack,
  syncWAFGeoIP,
  testWAFDigest,
  type WAFGlobalConfig,
  type WAFHeaderLimitRule,
  type WAFSensitiveReplaceRule,
  type WAFSimulateResult,
  type WAFSingleURLCCRule,
  type WAFURLEnhancedRule,
  type WAFURLMethodRule,
} from '../../api/waf';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { useIsAdmin } from '../../stores/auth';
import { CLOUDFLARE_CIDRS } from '../../utils/cdn';
import TrustedProxiesModal from './TrustedProxiesModal';

type ModalKey =
  | 'realIP'
  | 'cc'
  | 'autoBan'
  | 'attackAlert'
  | 'singleURLCC'
  | 'urlEnhanced'
  | 'challengeWhitelist'
  | 'httpFilter'
  | 'urlTypeBlock'
  | 'apiProtect'
  | 'spiderPool'
  | 'sqli'
  | 'xss'
  | 'upload'
  | 'scanner'
  | 'dirScan'
  | 'sensitiveReplace'
  | 'urlKeywords'
  | 'forbiddenWords'
  | null;

const MODAL_TITLES: Record<Exclude<ModalKey, null>, string> = {
  realIP: '设置CDN真实IP',
  cc: '设置CC防御',
  autoBan: '设置攻击次数拦截',
  attackAlert: '设置攻击告警',
  singleURLCC: '设置单URL CC防御',
  urlEnhanced: '设置URL增强模式',
  challengeWhitelist: '设置人机验证白名单',
  httpFilter: '设置HTTP请求过滤',
  urlTypeBlock: '设置URL请求类型拦截',
  apiProtect: '设置API接口防御',
  spiderPool: '设置蜘蛛池',
  sqli: '设置SQL注入防御',
  xss: '设置XSS防御',
  upload: '设置恶意文件上传防御',
  scanner: '设置恶意扫描器防御',
  dirScan: '设置目录扫描防御',
  sensitiveReplace: '设置敏感文字替换',
  urlKeywords: '设置URL关键词拦截',
  forbiddenWords: '设置违禁词拦截',
};

const ALL_HTTP_METHODS = [
  'GET',
  'POST',
  'HEAD',
  'PUT',
  'DELETE',
  'PATCH',
  'OPTIONS',
  'TRACE',
  'CONNECT',
  'PROPFIND',
  'MKCOL',
  'COPY',
  'MOVE',
  'LOCK',
  'UNLOCK',
];

const RESPONSE_STATUS_OPTIONS = [
  { value: 200, label: '200 正常访问' },
  { value: 403, label: '403 禁止访问' },
  { value: 404, label: '404 文件不存在' },
  { value: 444, label: '444 关闭连接' },
  { value: 500, label: '500 服务器内部错误' },
  { value: 502, label: '502 错误网关' },
  { value: 503, label: '503 服务不可用' },
];

function splitLines(text: string): string[] {
  return (text || '')
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

const VERIFY_LABELS: Record<string, string> = {
  js: '跳转验证',
  browser: '浏览器验证',
  human: '人机验证',
};

export default function GlobalSettings({
  siteId,
  siteName,
}: {
  siteId?: string;
  siteName?: string;
} = {}) {
  const isSiteMode = !!siteId;
  const isAdmin = useIsAdmin();
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const queryClient = useQueryClient();

  const [activeModal, setActiveModal] = useState<ModalKey>(null);
  const [trustedProxiesOpen, setTrustedProxiesOpen] = useState(false);
  const [modalForm] = Form.useForm();
  const [simResult, setSimResult] = useState<WAFSimulateResult | null>(null);
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState('');

  // List-based modal drafts & sub-modals
  const [singleURLRules, setSingleURLRules] = useState<WAFSingleURLCCRule[]>(
    [],
  );
  const [singleAddOpen, setSingleAddOpen] = useState(false);
  const [singleAddForm] = Form.useForm();

  const [urlEnhRules, setUrlEnhRules] = useState<WAFURLEnhancedRule[]>([]);
  const [urlEnhAddOpen, setUrlEnhAddOpen] = useState(false);
  const [urlEnhAddForm] = Form.useForm();

  const [whitelistPaths, setWhitelistPaths] = useState<string[]>([]);
  const [newWhitelistURL, setNewWhitelistURL] = useState('');

  // HTTP Filter modal state
  const [httpMethods, setHttpMethods] = useState<string[]>([]);
  const [headerLimits, setHeaderLimits] = useState<WAFHeaderLimitRule[]>([]);
  const [newHeaderName, setNewHeaderName] = useState('');
  const [newHeaderLen, setNewHeaderLen] = useState<number>(500);
  const [editingHeaderIdx, setEditingHeaderIdx] = useState<number | null>(null);
  const [httpDecodeBase64, setHttpDecodeBase64] = useState(false);
  const [httpMaxContentLength, setHttpMaxContentLength] = useState(800000);
  const [httpMaxPostParams, setHttpMaxPostParams] = useState(8000);
  const [httpMaxGetParams, setHttpMaxGetParams] = useState(1000);

  // URL Type Block modal state
  const [urlMethodRules, setUrlMethodRules] = useState<WAFURLMethodRule[]>([]);
  const [urlMethodAddOpen, setUrlMethodAddOpen] = useState(false);
  const [urlMethodAddForm] = Form.useForm();

  // Sensitive Replace modal state
  const [replaceRules, setReplaceRules] = useState<WAFSensitiveReplaceRule[]>(
    [],
  );
  const [newFind, setNewFind] = useState('');
  const [newReplace, setNewReplace] = useState('');

  // URL Keywords modal state
  const [urlKeywordList, setUrlKeywordList] = useState<string[]>([]);
  const [newUrlKeyword, setNewUrlKeyword] = useState('');
  const [urlKeywordStatus, setUrlKeywordStatus] = useState(403);

  const ccSingleIPEnabled = Form.useWatch('ccSingleIPEnabled', modalForm);

  const configQuery = useQuery({
    queryKey: isSiteMode ? ['waf-site-config', siteId] : ['waf-config'],
    queryFn: () =>
      isSiteMode
        ? getWAFSiteConfig(siteId!).then((res) => ({
            config: res.config,
            engine: res.engine,
            inheritGlobal: res.inheritGlobal,
          }))
        : getWAFConfig().then((res) => ({
            ...res,
            inheritGlobal: false,
          })),
  });

  const channelsQuery = useQuery({
    queryKey: ['waf-alert-channels'],
    queryFn: listWAFAlertChannels,
    enabled: activeModal === 'attackAlert',
  });

  const saveMutation = useMutation({
    mutationFn: (nextCfg: WAFGlobalConfig) =>
      isSiteMode
        ? saveWAFSiteConfig(siteId!, {
            inheritGlobal: false,
            config: nextCfg,
          })
        : saveWAFConfig(nextCfg),
    onSuccess: () => {
      message.success(
        isSiteMode ? '站点防护配置已保存并热更新' : 'WAF 配置已保存并热更新',
      );
      void queryClient.invalidateQueries({
        queryKey: isSiteMode ? ['waf-site-config', siteId] : ['waf-config'],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const resetMutation = useMutation({
    mutationFn: async () => {
      if (isSiteMode) {
        const globalRes = await getWAFConfig();
        return saveWAFSiteConfig(siteId!, {
          inheritGlobal: true,
          config: globalRes.config,
        });
      }
      return resetWAFConfig();
    },
    onSuccess: () => {
      message.success(
        isSiteMode ? '已恢复与全局设置一致' : '已恢复默认 WAF 配置',
      );
      void queryClient.invalidateQueries({
        queryKey: isSiteMode ? ['waf-site-config', siteId] : ['waf-config'],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const saveCDNMutation = useMutation({
    mutationFn: (values: {
      enabled: boolean;
      headersText: string;
      trustedProxiesText: string;
    }) =>
      saveWAFSiteCDN(siteId!, {
        enabled: values.enabled,
        headers: splitLines(values.headersText),
        trustedProxies: splitLines(values.trustedProxiesText),
      }),
    onSuccess: () => {
      setActiveModal(null);
      void message.success('站点 CDN 防护设置已保存');
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({
        queryKey: ['waf-site-config', siteId],
      });
    },
  });

  const simulateMutation = useMutation({
    mutationFn: simulateWAFAttack,
    onSuccess: (res) => {
      setSimResult(res);
    },
  });

  const syncGeoMutation = useMutation({
    mutationFn: syncWAFGeoIP,
    onSuccess: () => {
      message.success('IP 归属地库同步成功');
    },
  });

  const importMutation = useMutation({
    mutationFn: (cfg: WAFGlobalConfig) => importWAFConfig(cfg),
    onSuccess: () => {
      message.success('WAF 配置导入成功并已热更新');
      setImportOpen(false);
      setImportText('');
      void queryClient.invalidateQueries({ queryKey: ['waf-config'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  if (configQuery.isLoading || !configQuery.data) {
    return <Skeleton active />;
  }

  const cfg = configQuery.data.config;
  const engine = configQuery.data.engine;

  function patchAndSave(updater: (draft: WAFGlobalConfig) => void) {
    const next: WAFGlobalConfig = JSON.parse(JSON.stringify(cfg));
    updater(next);
    saveMutation.mutate(next);
  }

  function openSettingModal(key: ModalKey) {
    if (!key) return;
    modalForm.resetFields();
    switch (key) {
      case 'realIP':
        modalForm.setFieldsValue({
          enabled: cfg.realIP.enabled,
          headersText: (cfg.realIP.headers ?? []).join('\n'),
          trustedProxiesText: (cfg.realIP.trustedProxies ?? []).join('\n'),
        });
        break;
      case 'cc':
        modalForm.setFieldsValue({
          ccWindowSeconds: cfg.ccWindowSeconds,
          ccMaxRequests: cfg.ccMaxRequests,
          ccBlockSeconds: cfg.ccBlockSeconds || 7200,
          ccURLLevel: !!cfg.ccURLLevel,
          ccSingleIPEnabled: !!cfg.ccSingleIPEnabled,
          ccDailyMaxRequests: Math.max(5000, cfg.ccDailyMaxRequests || 5000),
          ccDailyMaxTrafficMB: cfg.ccDailyMaxTrafficMB || 1024,
          ccVerifyMode: cfg.ccVerifyMode || 'off',
        });
        break;
      case 'autoBan':
        modalForm.setFieldsValue({
          autoBanWindow: cfg.autoBanWindow,
          autoBanThreshold: cfg.autoBanThreshold,
          autoBanDuration: cfg.autoBanDuration ?? 86400,
          syncFirewall: cfg.syncFirewall,
        });
        break;
      case 'attackAlert':
        modalForm.setFieldsValue({
          windowSeconds: cfg.attackAlert.windowSeconds,
          threshold: cfg.attackAlert.threshold,
          cooldownSeconds: cfg.attackAlert.cooldownSeconds,
          channelIds: cfg.attackAlert.channelIds ?? [],
          digestEnabled: !!cfg.attackAlert.digestEnabled,
          digestFrequency: cfg.attackAlert.digestFrequency ?? 'daily',
          digestChannelIds: cfg.attackAlert.digestChannelIds ?? [],
        });
        break;
      case 'singleURLCC':
        setSingleURLRules([...(cfg.singleURLCC.rules ?? [])]);
        break;
      case 'urlEnhanced':
        setUrlEnhRules([...(cfg.urlEnhanced.rules ?? [])]);
        break;
      case 'challengeWhitelist':
        setWhitelistPaths([...(cfg.challengeWhitelist.paths ?? [])]);
        setNewWhitelistURL('');
        break;
      case 'httpFilter':
        setHttpMethods([...(cfg.httpFilter.allowedMethods ?? [])]);
        setHeaderLimits([...(cfg.httpFilter.headerLimits ?? [])]);
        setNewHeaderName('');
        setNewHeaderLen(500);
        setEditingHeaderIdx(null);
        setHttpDecodeBase64(!!cfg.httpFilter.decodeBase64);
        setHttpMaxContentLength(cfg.httpFilter.maxContentLength || 800000);
        setHttpMaxPostParams(cfg.httpFilter.maxPostParams || 8000);
        setHttpMaxGetParams(cfg.httpFilter.maxGetParams || 1000);
        break;
      case 'urlTypeBlock':
        setUrlMethodRules([...(cfg.urlTypeBlock.rules ?? [])]);
        break;
      case 'apiProtect':
        modalForm.setFieldsValue({
          responseStatus: cfg.apiProtect.responseStatus || 403,
          pathsText: (cfg.apiProtect.paths ?? []).join('\n'),
          windowSeconds: cfg.apiProtect.windowSeconds,
          maxRequests: cfg.apiProtect.maxRequests,
          requireJSON: cfg.apiProtect.requireJSON,
          maxBodyKB: cfg.apiProtect.maxBodyKB,
          requiredHeader: cfg.apiProtect.requiredHeader,
        });
        break;
      case 'spiderPool':
        modalForm.setFieldsValue({
          responseStatus: cfg.spiderPool.responseStatus || 403,
          allowSearchBots: cfg.spiderPool.allowSearchBots,
          allowedBotsText: (cfg.spiderPool.allowedBots ?? []).join('\n'),
          blockedBotsText: (cfg.spiderPool.blockedBots ?? []).join('\n'),
        });
        break;
      case 'sqli':
        modalForm.setFieldsValue({
          responseStatus: cfg.vulnDefense.sqliStatus || 403,
          responseHtml: cfg.vulnDefense.sqliHtml || '',
        });
        break;
      case 'xss':
        modalForm.setFieldsValue({
          responseStatus: cfg.vulnDefense.xssStatus || 403,
          responseHtml: cfg.vulnDefense.xssHtml || '',
        });
        break;
      case 'upload':
        modalForm.setFieldsValue({
          responseStatus: cfg.vulnDefense.uploadStatus || 403,
          responseHtml: cfg.vulnDefense.uploadHtml || '',
        });
        break;
      case 'scanner':
        modalForm.setFieldsValue({
          responseStatus: cfg.vulnDefense.scannerStatus || 403,
          scannerHeaderRegex: cfg.vulnDefense.scannerHeaderRegex || '',
          scannerCookieRegex: cfg.vulnDefense.scannerCookieRegex || '',
          scannerArgsRegex: cfg.vulnDefense.scannerArgsRegex || '',
        });
        break;
      case 'dirScan':
        modalForm.setFieldsValue({
          responseStatus: cfg.vulnDefense.dirScanStatus || 444,
          dirScanWindow: cfg.vulnDefense.dirScanWindow,
          dirScanThreshold: cfg.vulnDefense.dirScanThreshold,
        });
        break;
      case 'sensitiveReplace':
        setReplaceRules([...(cfg.sensitiveReplace.rules ?? [])]);
        setNewFind('');
        setNewReplace('');
        break;
      case 'urlKeywords':
        setUrlKeywordList([...(cfg.urlKeywords.keywords ?? [])]);
        setNewUrlKeyword('');
        setUrlKeywordStatus(cfg.urlKeywords.responseStatus || 403);
        break;
      case 'forbiddenWords':
        modalForm.setFieldsValue({
          responseStatus: cfg.forbiddenWords.responseStatus || 403,
          isRegex: cfg.forbiddenWords.isRegex,
          checkBody: cfg.forbiddenWords.checkBody,
          keywordsText: (cfg.forbiddenWords.keywords ?? []).join('\n'),
        });
        break;
    }
    setActiveModal(key);
  }

  async function handleSaveModal() {
    if (activeModal === 'singleURLCC') {
      patchAndSave((next) => {
        next.singleURLCC.rules = singleURLRules;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'urlEnhanced') {
      patchAndSave((next) => {
        next.urlEnhanced.rules = urlEnhRules;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'challengeWhitelist') {
      patchAndSave((next) => {
        next.challengeWhitelist.paths = whitelistPaths;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'httpFilter') {
      patchAndSave((next) => {
        next.httpFilter.allowedMethods = httpMethods;
        next.httpFilter.headerLimits = headerLimits;
        next.httpFilter.decodeBase64 = httpDecodeBase64;
        next.httpFilter.maxContentLength = httpMaxContentLength;
        next.httpFilter.maxPostParams = httpMaxPostParams;
        next.httpFilter.maxGetParams = httpMaxGetParams;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'urlTypeBlock') {
      patchAndSave((next) => {
        next.urlTypeBlock.rules = urlMethodRules;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'sensitiveReplace') {
      patchAndSave((next) => {
        next.sensitiveReplace.rules = replaceRules;
      });
      setActiveModal(null);
      return;
    }
    if (activeModal === 'urlKeywords') {
      patchAndSave((next) => {
        next.urlKeywords.keywords = urlKeywordList;
        next.urlKeywords.responseStatus = urlKeywordStatus;
      });
      setActiveModal(null);
      return;
    }

    const v = await modalForm.validateFields();
    if (activeModal === 'realIP') {
      saveCDNMutation.mutate(v);
      return;
    }
    patchAndSave((next) => {
      switch (activeModal) {
        case 'cc':
          next.ccWindowSeconds = v.ccWindowSeconds;
          next.ccMaxRequests = v.ccMaxRequests;
          next.ccBlockSeconds = v.ccBlockSeconds;
          next.ccURLLevel = !!v.ccURLLevel;
          next.ccSingleIPEnabled = !!v.ccSingleIPEnabled;
          next.ccDailyMaxRequests = v.ccDailyMaxRequests ?? 5000;
          next.ccDailyMaxTrafficMB = v.ccDailyMaxTrafficMB ?? 1024;
          next.ccVerifyMode = v.ccVerifyMode ?? 'off';
          next.ccAction = 'block';
          break;
        case 'autoBan':
          next.autoBanWindow = v.autoBanWindow;
          next.autoBanThreshold = v.autoBanThreshold;
          next.autoBanDuration = v.autoBanDuration;
          next.syncFirewall = !!v.syncFirewall;
          break;
        case 'attackAlert':
          next.attackAlert = {
            ...next.attackAlert,
            windowSeconds: v.windowSeconds,
            threshold: v.threshold,
            cooldownSeconds: v.cooldownSeconds,
            channelIds: v.channelIds ?? [],
            digestEnabled: !!v.digestEnabled,
            digestFrequency:
              v.digestFrequency === 'weekly' ? 'weekly' : 'daily',
            digestChannelIds: v.digestChannelIds ?? [],
          };
          break;
        case 'apiProtect':
          next.apiProtect = {
            ...next.apiProtect,
            responseStatus: v.responseStatus,
            paths: splitLines(v.pathsText),
            windowSeconds: v.windowSeconds,
            maxRequests: v.maxRequests,
            requireJSON: !!v.requireJSON,
            maxBodyKB: v.maxBodyKB,
            requiredHeader: v.requiredHeader ?? '',
          };
          break;
        case 'spiderPool':
          next.spiderPool = {
            ...next.spiderPool,
            responseStatus: v.responseStatus,
            allowSearchBots: !!v.allowSearchBots,
            allowedBots: splitLines(v.allowedBotsText),
            blockedBots: splitLines(v.blockedBotsText),
          };
          break;
        case 'sqli':
          next.vulnDefense.sqliStatus = v.responseStatus;
          next.vulnDefense.sqliHtml = v.responseHtml ?? '';
          break;
        case 'xss':
          next.vulnDefense.xssStatus = v.responseStatus;
          next.vulnDefense.xssHtml = v.responseHtml ?? '';
          break;
        case 'upload':
          next.vulnDefense.uploadStatus = v.responseStatus;
          next.vulnDefense.uploadHtml = v.responseHtml ?? '';
          break;
        case 'scanner':
          next.vulnDefense.scannerStatus = v.responseStatus;
          next.vulnDefense.scannerHeaderRegex = v.scannerHeaderRegex ?? '';
          next.vulnDefense.scannerCookieRegex = v.scannerCookieRegex ?? '';
          next.vulnDefense.scannerArgsRegex = v.scannerArgsRegex ?? '';
          break;
        case 'dirScan':
          next.vulnDefense.dirScanStatus = v.responseStatus;
          next.vulnDefense.dirScanWindow = v.dirScanWindow;
          next.vulnDefense.dirScanThreshold = v.dirScanThreshold;
          break;
        case 'forbiddenWords':
          next.forbiddenWords = {
            ...next.forbiddenWords,
            responseStatus: v.responseStatus,
            isRegex: !!v.isRegex,
            checkBody: !!v.checkBody,
            keywords: splitLines(v.keywordsText),
          };
          break;
      }
    });
    setActiveModal(null);
  }

  async function handleExport() {
    const data = await exportWAFConfig();
    const blob = new Blob([JSON.stringify(data, null, 2)], {
      type: 'application/json',
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `ezpanel-waf-config-${new Date().toISOString().slice(0, 10)}.json`;
    a.click();
    URL.revokeObjectURL(url);
    message.success('WAF 配置已导出');
  }

  function handleImportSubmit() {
    try {
      const parsed = JSON.parse(importText) as WAFGlobalConfig;
      importMutation.mutate(parsed);
    } catch {
      message.error('JSON 格式无效，请检查导入内容');
    }
  }

  type FeatureRow = {
    key: string;
    modalKey?: Exclude<ModalKey, null | 'realIP'>;
    extraButton?: React.ReactNode;
    title: string;
    desc: string;
    checked: boolean;
    onToggle: (checked: boolean) => void;
  };

  function renderFeatureList(rows: FeatureRow[]) {
    return (
      <div>
        {rows.map((row, idx) => (
          <Flex
            key={row.key}
            justify="space-between"
            align="center"
            gap={SPACING.md}
            style={{
              padding: '10px 4px',
              borderBottom:
                idx === rows.length - 1
                  ? 'none'
                  : `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <div style={{ minWidth: 0, flex: 1 }}>
              <Typography.Text strong style={{ fontSize: 13.5 }}>
                {row.title}
              </Typography.Text>
              <Typography.Text
                type="secondary"
                style={{ display: 'block', fontSize: 12 }}
              >
                {row.desc}
              </Typography.Text>
            </div>
            <Space size={10} style={{ flexShrink: 0 }}>
              <Switch
                size="small"
                checked={row.checked}
                loading={saveMutation.isPending}
                onChange={row.onToggle}
              />
              {row.extraButton}
              {row.modalKey && (
                <Button
                  size="small"
                  icon={<Settings size={13} />}
                  onClick={() => openSettingModal(row.modalKey!)}
                >
                  设置
                </Button>
              )}
            </Space>
          </Flex>
        ))}
      </div>
    );
  }

  const syncGeoBtn = (
    <Button
      size="small"
      icon={<RefreshCw size={12} />}
      loading={syncGeoMutation.isPending}
      onClick={() => syncGeoMutation.mutate()}
    >
      同步IP库
    </Button>
  );

  const ccFeatures: FeatureRow[] = [
    {
      key: 'cc',
      modalKey: 'cc',
      title: 'CC 防御',
      desc: `${cfg.ccWindowSeconds} 秒内最多 ${cfg.ccMaxRequests} 次，触发封锁 ${cfg.ccBlockSeconds || 7200} 秒（444 关闭连接）`,
      checked: cfg.ccEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.ccEnabled = v;
        }),
    },
    {
      key: 'autoBan',
      modalKey: 'autoBan',
      title: '攻击次数拦截',
      desc: `${cfg.autoBanWindow} 秒内命中 ${cfg.autoBanThreshold} 次自动封禁 ${cfg.autoBanDuration ?? 86400} 秒（444 关闭连接）`,
      checked: cfg.autoBanEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.autoBanEnabled = v;
        }),
    },
    {
      key: 'attackAlert',
      modalKey: 'attackAlert',
      title: '攻击告警',
      desc: `与面板告警通道联动（${cfg.attackAlert.windowSeconds} 秒内达 ${cfg.attackAlert.threshold} 次触发通知）`,
      checked: cfg.attackAlert.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.attackAlert.enabled = v;
        }),
    },
    {
      key: 'staticProtect',
      title: '静态文件防护',
      desc: '开启后静态文件也将计入 CC 防御统计，默认不计入统计',
      checked: cfg.staticProtect.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.staticProtect.enabled = v;
        }),
    },
    {
      key: 'singleURLCC',
      modalKey: 'singleURLCC',
      title: '单 URL CC 防御',
      desc: `已配置 ${cfg.singleURLCC.rules?.length ?? 0} 条独立 URL 限频规则`,
      checked: cfg.singleURLCC.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.singleURLCC.enabled = v;
        }),
    },
    {
      key: 'urlEnhanced',
      modalKey: 'urlEnhanced',
      title: 'URL 增强模式',
      desc: `已配置 ${cfg.urlEnhanced.rules?.length ?? 0} 条 URL / 正则增强验证规则`,
      checked: cfg.urlEnhanced.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlEnhanced.enabled = v;
        }),
    },
    {
      key: 'challengeWhitelist',
      modalKey: 'challengeWhitelist',
      title: '人机验证白名单',
      desc: `已配置 ${cfg.challengeWhitelist.paths?.length ?? 0} 条免校验 URL 地址`,
      checked: cfg.challengeWhitelist.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.challengeWhitelist.enabled = v;
        }),
    },
  ];

  const accessFeatures: FeatureRow[] = [
    {
      key: 'nonBrowser',
      title: '非浏览器拦截',
      desc: '内置真实浏览器特征校验（自动放行 Google/百度/必应等主流搜索引擎爬虫）',
      checked: cfg.nonBrowser.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.nonBrowser.enabled = v;
        }),
    },
    {
      key: 'httpFilter',
      modalKey: 'httpFilter',
      title: 'HTTP 请求过滤',
      desc: '校验请求类型、请求头长度限制与请求内容/参数数量上限',
      checked: cfg.httpFilter.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.httpFilter.enabled = v;
        }),
    },
    {
      key: 'geoBlockForeign',
      title: '禁止国外访问',
      desc: '仅允许中国大陆 IPv4 与内网访问，命中直接 444 关闭连接',
      checked: cfg.geoBlockForeign.enabled,
      extraButton: syncGeoBtn,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.geoBlockForeign.enabled = v;
          if (v) d.geoBlockDomestic.enabled = false;
        }),
    },
    {
      key: 'geoBlockDomestic',
      title: '禁止国内访问',
      desc: '拦截中国大陆 IPv4 访问（与禁止国外互斥），命中直接 444 关闭连接',
      checked: cfg.geoBlockDomestic.enabled,
      extraButton: syncGeoBtn,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.geoBlockDomestic.enabled = v;
          if (v) d.geoBlockForeign.enabled = false;
        }),
    },
    {
      key: 'urlTypeBlock',
      modalKey: 'urlTypeBlock',
      title: 'URL 请求类型拦截',
      desc: `按 URL 规则拦截或只放行指定 HTTP 方法（${cfg.urlTypeBlock.rules?.length ?? 0} 条）`,
      checked: cfg.urlTypeBlock.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlTypeBlock.enabled = v;
        }),
    },
    {
      key: 'apiProtect',
      modalKey: 'apiProtect',
      title: 'API 接口防御',
      desc: '针对 /api/ 路径执行独立限流、JSON 校验、Body 大小与请求头限制',
      checked: cfg.apiProtect.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.apiProtect.enabled = v;
        }),
    },
    {
      key: 'spiderPool',
      modalKey: 'spiderPool',
      title: '蜘蛛池',
      desc: '放行主流搜索引擎蜘蛛，拦截恶意 SEO 采集爬虫',
      checked: cfg.spiderPool.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.spiderPool.enabled = v;
        }),
    },
  ];

  const vulnFeatures: FeatureRow[] = [
    {
      key: 'sqli',
      modalKey: 'sqli',
      title: 'SQL 注入防御',
      desc: '检测 URL 参数与 POST 请求体中的 SQL 注入特征',
      checked: cfg.vulnDefense.sqliEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.sqliEnabled = v;
        }),
    },
    {
      key: 'xss',
      modalKey: 'xss',
      title: 'XSS 防御',
      desc: '检测跨站脚本标签、事件处理器及危险伪协议',
      checked: cfg.vulnDefense.xssEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.xssEnabled = v;
        }),
    },
    {
      key: 'rce',
      title: '命令执行拦截',
      desc: '拦截 Shell 命令拼接、PHP 危险函数及 JNDI 注入',
      checked: cfg.vulnDefense.rceEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.rceEnabled = v;
        }),
    },
    {
      key: 'sensitive',
      title: '敏感信息检测',
      desc: '拦截敏感文件泄露及响应体中的 SQL/PHP/堆栈报错与手机号信息',
      checked: cfg.vulnDefense.sensitiveEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.sensitiveEnabled = v;
        }),
    },
    {
      key: 'upload',
      modalKey: 'upload',
      title: '恶意文件上传防御',
      desc: '拦截上传表单与静态目录中的高危动态脚本扩展名',
      checked: cfg.vulnDefense.uploadEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.uploadEnabled = v;
        }),
    },
    {
      key: 'customRules',
      title: '自定义规则拦截',
      desc: '启用「防护规则」页面中配置的用户自定义规则',
      checked: cfg.vulnDefense.customRulesEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.customRulesEnabled = v;
        }),
    },
    {
      key: 'scanner',
      modalKey: 'scanner',
      title: '恶意扫描器防御',
      desc: '基于 Header / Cookie / Args 正则拦截漏洞扫描器探测',
      checked: cfg.vulnDefense.scannerEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.scannerEnabled = v;
        }),
    },
    {
      key: 'dirScan',
      modalKey: 'dirScan',
      title: '目录扫描防御',
      desc: `单 IP ${cfg.vulnDefense.dirScanWindow} 秒内 404 达 ${cfg.vulnDefense.dirScanThreshold} 次触发目录扫描告警`,
      checked: cfg.vulnDefense.dirScanEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.dirScanEnabled = v;
        }),
    },
  ];

  const sensitiveFeatures: FeatureRow[] = [
    {
      key: 'sensitiveReplace',
      modalKey: 'sensitiveReplace',
      title: '敏感文字替换',
      desc: `在响应正文自动替换敏感词（已配置 ${cfg.sensitiveReplace.rules?.length ?? 0} 条规则）`,
      checked: cfg.sensitiveReplace.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.sensitiveReplace.enabled = v;
        }),
    },
    {
      key: 'urlKeywords',
      modalKey: 'urlKeywords',
      title: 'URL 关键词拦截',
      desc: `拦截包含指定关键词的 URL 请求（${cfg.urlKeywords.keywords?.length ?? 0} 条）`,
      checked: cfg.urlKeywords.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlKeywords.enabled = v;
        }),
    },
    {
      key: 'forbiddenWords',
      modalKey: 'forbiddenWords',
      title: '违禁词拦截',
      desc: `拦截 URL 与 POST 表单中的违禁词（${cfg.forbiddenWords.keywords?.length ?? 0} 条）`,
      checked: cfg.forbiddenWords.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.forbiddenWords.enabled = v;
        }),
    },
  ];

  const modalWidth =
    activeModal === 'sqli' ||
    activeModal === 'xss' ||
    activeModal === 'upload' ||
    activeModal === 'httpFilter' ||
    activeModal === 'urlTypeBlock' ||
    activeModal === 'scanner'
      ? 740
      : activeModal === 'singleURLCC' ||
          activeModal === 'urlEnhanced' ||
          activeModal === 'challengeWhitelist' ||
          activeModal === 'sensitiveReplace' ||
          activeModal === 'urlKeywords'
        ? 680
        : 600;

  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      {/* 最顶部：防火墙总开关卡片 */}
      <Card size="small">
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={SPACING.md}
        >
          <Space size={SPACING.md} wrap>
            <Space size={8}>
              <Shield
                size={18}
                color={
                  cfg.enabled ? token.colorSuccess : token.colorTextTertiary
                }
              />
              <Typography.Text strong style={{ fontSize: 15 }}>
                {isSiteMode
                  ? `${siteName || '站点'} 独立防护开关`
                  : 'WAF 防火墙总开关'}
              </Typography.Text>
              {isSiteMode && configQuery.data.inheritGlobal && (
                <Tag color="blue">当前与全局一致</Tag>
              )}
              <Switch
                checked={cfg.enabled}
                loading={saveMutation.isPending}
                onChange={(v) =>
                  patchAndSave((d) => {
                    d.enabled = v;
                  })
                }
              />
            </Space>
            <Select
              size="small"
              value={cfg.mode}
              style={{ width: 128 }}
              onChange={(v) =>
                patchAndSave((d) => {
                  d.mode = v;
                })
              }
              options={[
                { value: 'block', label: '拦截模式' },
                { value: 'observe', label: '仅观察模式' },
              ]}
            />
            <Tag color={engine.engineMounted ? 'success' : 'default'}>
              {engine.engineMounted ? '引擎已挂载' : '未挂载'}
            </Tag>
            {isSiteMode && isAdmin && (
              <Button
                size="small"
                icon={<Globe size={13} />}
                onClick={() => openSettingModal('realIP')}
              >
                CDN 防护：{cfg.realIP.enabled ? '已开启' : '未开启'}
              </Button>
            )}
          </Space>

          <Space wrap>
            {!isSiteMode && (
              <>
                {isAdmin && (
                  <Button
                    icon={<Globe size={14} />}
                    onClick={() => setTrustedProxiesOpen(true)}
                  >
                    可信代理
                  </Button>
                )}
                <Button
                  icon={<Bug size={14} />}
                  loading={simulateMutation.isPending}
                  onClick={() => simulateMutation.mutate()}
                >
                  模拟攻击
                </Button>
                <Button
                  icon={<Download size={14} />}
                  onClick={() => void handleExport()}
                >
                  导出配置
                </Button>
                <Button
                  icon={<Upload size={14} />}
                  onClick={() => setImportOpen(true)}
                >
                  导入配置
                </Button>
              </>
            )}
            <Popconfirm
              title={
                isSiteMode
                  ? '确认恢复与全局 WAF 配置一致？'
                  : '确认恢复默认 WAF 配置？'
              }
              description={
                isSiteMode
                  ? '将清空该站点独立覆盖配置并继承全局设置。'
                  : '当前全局开关、CC、过滤与敏感词设置将被重置。'
              }
              onConfirm={() => resetMutation.mutate()}
            >
              <Button danger icon={<RotateCcw size={14} />}>
                {isSiteMode ? '恢复与全局一致' : '恢复默认配置'}
              </Button>
            </Popconfirm>
          </Space>
        </Flex>
      </Card>

      {/* 4 个功能卡片 */}
      <Row gutter={[SPACING.lg, SPACING.lg]}>
        <Col xs={24} xl={12}>
          <Card
            size="small"
            title={
              <Space size={8}>
                <Zap size={16} color={token.colorWarning} />
                <span>防 CC 攻击</span>
              </Space>
            }
          >
            {renderFeatureList(ccFeatures)}
          </Card>
        </Col>
        <Col xs={24} xl={12}>
          <Card
            size="small"
            title={
              <Space size={8}>
                <Globe size={16} color={token.colorPrimary} />
                <span>访问过滤</span>
              </Space>
            }
          >
            {renderFeatureList(accessFeatures)}
          </Card>
        </Col>
        <Col xs={24} xl={12}>
          <Card
            size="small"
            title={
              <Space size={8}>
                <ShieldAlert size={16} color={token.colorError} />
                <span>网站漏洞防御</span>
              </Space>
            }
          >
            {renderFeatureList(vulnFeatures)}
          </Card>
        </Col>
        <Col xs={24} xl={12}>
          <Card
            size="small"
            title={
              <Space size={8}>
                <FileWarning size={16} color={token.colorWarning} />
                <span>敏感词</span>
              </Space>
            }
          >
            {renderFeatureList(sensitiveFeatures)}
          </Card>
        </Col>
      </Row>

      {trustedProxiesOpen && (
        <TrustedProxiesModal onClose={() => setTrustedProxiesOpen(false)} />
      )}

      {/* 各功能设置模态框 */}
      <Modal
        open={!!activeModal}
        title={activeModal ? MODAL_TITLES[activeModal] : '规则设置'}
        okText="保存设置"
        confirmLoading={
          activeModal === 'realIP'
            ? saveCDNMutation.isPending
            : saveMutation.isPending
        }
        onOk={() => void handleSaveModal()}
        onCancel={() => setActiveModal(null)}
        width={modalWidth}
      >
        {activeModal === 'singleURLCC' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex justify="space-between" align="center">
              <Typography.Text type="secondary">
                针对指定 URL 路径单独设置访问频控，超出阈值直接 444 关闭连接。
              </Typography.Text>
              <Button
                type="primary"
                icon={<Plus size={14} />}
                onClick={() => {
                  singleAddForm.resetFields();
                  singleAddForm.setFieldsValue({
                    windowSeconds: 60,
                    maxRequests: 60,
                  });
                  setSingleAddOpen(true);
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(r) => `${r.path}:${r.windowSeconds}:${r.maxRequests}`}
              pagination={false}
              dataSource={singleURLRules}
              columns={[
                {
                  title: 'URL',
                  dataIndex: 'path',
                  render: (v: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {v}
                    </Typography.Text>
                  ),
                },
                { title: '访问次数', dataIndex: 'maxRequests', width: 100 },
                {
                  title: '访问时间',
                  dataIndex: 'windowSeconds',
                  width: 100,
                  render: (v: number) => `${v} 秒`,
                },
                {
                  title: '操作',
                  width: 80,
                  render: (_, __, idx) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setSingleURLRules((prev) =>
                          prev.filter((_, i) => i !== idx),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : activeModal === 'urlEnhanced' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex justify="space-between" align="center">
              <Typography.Text type="secondary">
                对指定 URL 或正则匹配的请求执行增强人机/浏览器/跳转验证。
              </Typography.Text>
              <Button
                type="primary"
                icon={<Plus size={14} />}
                onClick={() => {
                  urlEnhAddForm.resetFields();
                  urlEnhAddForm.setFieldsValue({
                    matchType: 'url',
                    verifyMode: 'js',
                  });
                  setUrlEnhAddOpen(true);
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(r, i) => `${r.matchType}:${r.url}:${i}`}
              pagination={false}
              dataSource={urlEnhRules}
              columns={[
                {
                  title: 'URL',
                  dataIndex: 'url',
                  render: (v: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {v}
                    </Typography.Text>
                  ),
                },
                {
                  title: '参数值',
                  dataIndex: 'params',
                  render: (ps: string[]) =>
                    ps?.length ? ps.join(', ') : <Tag>空参数</Tag>,
                },
                {
                  title: '匹配方式',
                  dataIndex: 'matchType',
                  width: 100,
                  render: (v: string) =>
                    v === 'regex' ? '正则匹配' : 'URL 匹配',
                },
                {
                  title: '验证方式',
                  dataIndex: 'verifyMode',
                  width: 110,
                  render: (v: string) => VERIFY_LABELS[v] ?? v,
                },
                {
                  title: '操作',
                  width: 80,
                  render: (_, __, idx) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setUrlEnhRules((prev) =>
                          prev.filter((_, i) => i !== idx),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : activeModal === 'challengeWhitelist' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex gap={SPACING.sm} align="center">
              <Typography.Text style={{ flexShrink: 0 }}>
                URL地址
              </Typography.Text>
              <Input
                value={newWhitelistURL}
                onChange={(e) => setNewWhitelistURL(e.target.value)}
                placeholder="请输入免校验的 URL 地址，如 /api/public"
                style={{ fontFamily: MONO_FONT, flex: 1 }}
                onPressEnter={() => {
                  const val = newWhitelistURL.trim();
                  if (!val) return;
                  if (!val.startsWith('/')) {
                    message.warning('URL 地址须以 / 开头');
                    return;
                  }
                  if (!whitelistPaths.includes(val)) {
                    setWhitelistPaths((prev) => [...prev, val]);
                  }
                  setNewWhitelistURL('');
                }}
              />
              <Button
                type="primary"
                onClick={() => {
                  const val = newWhitelistURL.trim();
                  if (!val) return;
                  if (!val.startsWith('/')) {
                    message.warning('URL 地址须以 / 开头');
                    return;
                  }
                  if (!whitelistPaths.includes(val)) {
                    setWhitelistPaths((prev) => [...prev, val]);
                  }
                  setNewWhitelistURL('');
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(v) => v}
              pagination={false}
              dataSource={whitelistPaths}
              columns={[
                {
                  title: 'URL',
                  render: (_, record: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {record}
                    </Typography.Text>
                  ),
                },
                {
                  title: '操作',
                  width: 90,
                  align: 'right',
                  render: (_, record: string) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setWhitelistPaths((prev) =>
                          prev.filter((p) => p !== record),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : activeModal === 'httpFilter' ? (
          <Tabs
            items={[
              {
                key: 'methods',
                label: '请求类型过滤',
                children: (
                  <Table
                    size="small"
                    rowKey={(m) => m}
                    pagination={false}
                    scroll={{ y: 360 }}
                    dataSource={ALL_HTTP_METHODS}
                    columns={[
                      {
                        title: '请求类型',
                        render: (_, m: string) => (
                          <Typography.Text
                            strong
                            style={{ fontFamily: MONO_FONT }}
                          >
                            {m}
                          </Typography.Text>
                        ),
                      },
                      {
                        title: '状态',
                        width: 100,
                        align: 'right',
                        render: (_, m: string) => (
                          <Switch
                            size="small"
                            checked={httpMethods.includes(m)}
                            onChange={(checked) => {
                              setHttpMethods((prev) =>
                                checked
                                  ? Array.from(new Set([...prev, m]))
                                  : prev.filter((item) => item !== m),
                              );
                            }}
                          />
                        ),
                      },
                    ]}
                  />
                ),
              },
              {
                key: 'headers',
                label: '请求头过滤',
                children: (
                  <Space
                    direction="vertical"
                    size="middle"
                    style={{ width: '100%' }}
                  >
                    <Flex gap={SPACING.sm} align="center">
                      <Input
                        value={newHeaderName}
                        onChange={(e) => setNewHeaderName(e.target.value)}
                        placeholder="Header 名称，如 user-agent"
                        style={{ fontFamily: MONO_FONT, flex: 1 }}
                      />
                      <InputNumber
                        min={1}
                        max={1048576}
                        value={newHeaderLen}
                        onChange={(v) => setNewHeaderLen(v ?? 500)}
                        placeholder="长度"
                        addonAfter="字节"
                        style={{ width: 160 }}
                      />
                      <Button
                        type="primary"
                        onClick={() => {
                          const name = newHeaderName.trim().toLowerCase();
                          if (!name) return;
                          if (editingHeaderIdx !== null) {
                            setHeaderLimits((prev) =>
                              prev.map((item, idx) =>
                                idx === editingHeaderIdx
                                  ? { name, maxLength: newHeaderLen }
                                  : item,
                              ),
                            );
                            setEditingHeaderIdx(null);
                          } else {
                            setHeaderLimits((prev) => {
                              const idx = prev.findIndex(
                                (x) => x.name === name,
                              );
                              if (idx >= 0) {
                                return prev.map((x, i) =>
                                  i === idx
                                    ? { name, maxLength: newHeaderLen }
                                    : x,
                                );
                              }
                              return [
                                ...prev,
                                { name, maxLength: newHeaderLen },
                              ];
                            });
                          }
                          setNewHeaderName('');
                          setNewHeaderLen(500);
                        }}
                      >
                        {editingHeaderIdx !== null ? '保存' : '添加'}
                      </Button>
                    </Flex>
                    <Table
                      size="small"
                      rowKey={(r) => r.name}
                      pagination={false}
                      scroll={{ y: 320 }}
                      dataSource={headerLimits}
                      columns={[
                        {
                          title: 'Header',
                          dataIndex: 'name',
                          render: (v: string) => (
                            <Typography.Text style={{ fontFamily: MONO_FONT }}>
                              {v}
                            </Typography.Text>
                          ),
                        },
                        { title: '长度', dataIndex: 'maxLength', width: 110 },
                        {
                          title: '操作',
                          width: 120,
                          render: (_, r, idx) => (
                            <Space size={4}>
                              <Button
                                size="small"
                                type="link"
                                onClick={() => {
                                  setEditingHeaderIdx(idx);
                                  setNewHeaderName(r.name);
                                  setNewHeaderLen(r.maxLength);
                                }}
                              >
                                编辑
                              </Button>
                              <Button
                                size="small"
                                type="link"
                                danger
                                onClick={() =>
                                  setHeaderLimits((prev) =>
                                    prev.filter((_, i) => i !== idx),
                                  )
                                }
                              >
                                删除
                              </Button>
                            </Space>
                          ),
                        },
                      ]}
                    />
                  </Space>
                ),
              },
              {
                key: 'limits',
                label: '请求数量过滤',
                children: (
                  <Form
                    layout="horizontal"
                    labelCol={{ flex: '180px' }}
                    wrapperCol={{ flex: 1 }}
                    colon={false}
                  >
                    <Form.Item label="解析base64加密字符串">
                      <Switch
                        checked={httpDecodeBase64}
                        onChange={setHttpDecodeBase64}
                      />
                    </Form.Item>
                    <Form.Item label="最长内容">
                      <InputNumber
                        min={1024}
                        max={104857600}
                        value={httpMaxContentLength}
                        onChange={(v) => setHttpMaxContentLength(v ?? 800000)}
                        addonAfter="字节"
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item label="Post最大参数">
                      <InputNumber
                        min={1}
                        max={100000}
                        value={httpMaxPostParams}
                        onChange={(v) => setHttpMaxPostParams(v ?? 8000)}
                        addonAfter="个"
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item label="Get最大参数">
                      <InputNumber
                        min={1}
                        max={100000}
                        value={httpMaxGetParams}
                        onChange={(v) => setHttpMaxGetParams(v ?? 1000)}
                        addonAfter="个"
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                  </Form>
                ),
              },
            ]}
          />
        ) : activeModal === 'urlTypeBlock' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex justify="space-between" align="center">
              <Typography.Text type="secondary">
                配置指定 URL 允许或拦截的 HTTP 请求类型。
              </Typography.Text>
              <Button
                type="primary"
                icon={<Plus size={14} />}
                onClick={() => {
                  urlMethodAddForm.resetFields();
                  urlMethodAddForm.setFieldsValue({
                    mode: 'block',
                    methods: ['TRACE', 'CONNECT'],
                  });
                  setUrlMethodAddOpen(true);
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(r, i) => `${r.url}:${r.mode}:${i}`}
              pagination={false}
              dataSource={urlMethodRules}
              columns={[
                {
                  title: 'URL',
                  dataIndex: 'url',
                  render: (v: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {v}
                    </Typography.Text>
                  ),
                },
                {
                  title: '类型',
                  dataIndex: 'mode',
                  width: 90,
                  render: (v: string) =>
                    v === 'allow_only' ? (
                      <Tag color="blue">只放行</Tag>
                    ) : (
                      <Tag color="red">拦截</Tag>
                    ),
                },
                {
                  title: '请求类型',
                  dataIndex: 'methods',
                  render: (ms: string[]) => ms.join(', '),
                },
                {
                  title: '操作',
                  width: 80,
                  render: (_, __, idx) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setUrlMethodRules((prev) =>
                          prev.filter((_, i) => i !== idx),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : activeModal === 'sensitiveReplace' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex gap={SPACING.sm} align="center">
              <Input
                value={newFind}
                onChange={(e) => setNewFind(e.target.value)}
                placeholder="敏感文字"
                style={{ flex: 1 }}
              />
              <Input
                value={newReplace}
                onChange={(e) => setNewReplace(e.target.value)}
                placeholder="替换文字（默认 ***）"
                style={{ flex: 1 }}
              />
              <Button
                type="primary"
                onClick={() => {
                  const f = newFind.trim();
                  if (!f) return;
                  setReplaceRules((prev) => [
                    ...prev,
                    { find: f, replace: newReplace || '***' },
                  ]);
                  setNewFind('');
                  setNewReplace('');
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(r, i) => `${r.find}:${i}`}
              pagination={false}
              dataSource={replaceRules}
              columns={[
                { title: '敏感文字', dataIndex: 'find' },
                { title: '替换文字', dataIndex: 'replace' },
                {
                  title: '操作',
                  width: 80,
                  render: (_, __, idx) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setReplaceRules((prev) =>
                          prev.filter((_, i) => i !== idx),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : activeModal === 'urlKeywords' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex gap={SPACING.sm} align="center">
              <Input
                value={newUrlKeyword}
                onChange={(e) => setNewUrlKeyword(e.target.value)}
                placeholder="请输入 URL 关键词"
                style={{ fontFamily: MONO_FONT, flex: 1 }}
                onPressEnter={() => {
                  const kw = newUrlKeyword.trim();
                  if (!kw) return;
                  if (!urlKeywordList.includes(kw)) {
                    setUrlKeywordList((prev) => [...prev, kw]);
                  }
                  setNewUrlKeyword('');
                }}
              />
              <Select
                value={urlKeywordStatus}
                onChange={setUrlKeywordStatus}
                style={{ width: 170 }}
                options={RESPONSE_STATUS_OPTIONS}
              />
              <Button
                type="primary"
                onClick={() => {
                  const kw = newUrlKeyword.trim();
                  if (!kw) return;
                  if (!urlKeywordList.includes(kw)) {
                    setUrlKeywordList((prev) => [...prev, kw]);
                  }
                  setNewUrlKeyword('');
                }}
              >
                添加
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(v) => v}
              pagination={false}
              dataSource={urlKeywordList}
              columns={[
                {
                  title: 'URL',
                  render: (_, record: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {record}
                    </Typography.Text>
                  ),
                },
                {
                  title: '操作',
                  width: 90,
                  align: 'right',
                  render: (_, record: string) => (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() =>
                        setUrlKeywordList((prev) =>
                          prev.filter((item) => item !== record),
                        )
                      }
                    >
                      删除
                    </Button>
                  ),
                },
              ]}
            />
          </Space>
        ) : (
          <Form
            form={modalForm}
            layout="horizontal"
            labelCol={{ flex: '132px' }}
            wrapperCol={{ flex: 1 }}
            colon={false}
          >
            {activeModal === 'realIP' && (
              <>
                <Alert
                  type="info"
                  showIcon
                  style={{ marginBottom: 12 }}
                  message="开启后自动匹配面板的可信代理。站点单独配置可补充其他代理，WAF 按核验后的访客 IP 执行 IP 规则。"
                />
                <Form.Item
                  name="enabled"
                  label="启用 CDN 防护"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="headersText" label="提取请求头">
                  <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item
                  name="trustedProxiesText"
                  label="可信代理IP"
                  extra={
                    <Button
                      size="small"
                      type="link"
                      style={{ padding: 0 }}
                      onClick={() => {
                        const prev = splitLines(
                          modalForm.getFieldValue('trustedProxiesText') || '',
                        );
                        const merged = Array.from(
                          new Set([...prev, ...CLOUDFLARE_CIDRS]),
                        );
                        modalForm.setFieldValue(
                          'trustedProxiesText',
                          merged.join('\n'),
                        );
                      }}
                    >
                      + 追加 Cloudflare 回源网段
                    </Button>
                  }
                >
                  <Input.TextArea rows={5} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {activeModal === 'cc' && (
              <>
                <Form.Item
                  name="ccWindowSeconds"
                  label="访问时间"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={3600}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccMaxRequests"
                  label="访问次数"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter="次"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccBlockSeconds"
                  label="封锁时间"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={31536000}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccURLLevel"
                  label="URL级防御"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="ccSingleIPEnabled"
                  label="单IP防御"
                  valuePropName="checked"
                  extra="统计每个 IP 今日访问次数与流量，以先到达者为准直接 444 拦截"
                >
                  <Switch />
                </Form.Item>
                {ccSingleIPEnabled && (
                  <>
                    <Form.Item
                      name="ccDailyMaxRequests"
                      label="今日最大访问次数"
                      rules={[
                        { required: true },
                        {
                          type: 'number',
                          min: 5000,
                          message: '默认最大访问次数不能设置低于 5000 次',
                        },
                      ]}
                    >
                      <InputNumber
                        min={5000}
                        max={10000000}
                        addonAfter="次"
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item
                      name="ccDailyMaxTrafficMB"
                      label="今日最大流量"
                      rules={[{ required: true }]}
                    >
                      <InputNumber
                        min={1}
                        max={1048576}
                        addonAfter="MB"
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                  </>
                )}
                <Form.Item
                  name="ccVerifyMode"
                  label="访问验证方式"
                  extra="开启后即使未触发频率规则也会主动执行增强验证（默认关闭）"
                >
                  <Select
                    options={[
                      { value: 'off', label: '关闭' },
                      { value: 'browser', label: '浏览器验证' },
                      { value: 'human', label: '人机验证' },
                      { value: 'js', label: 'JS跳转验证' },
                    ]}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'autoBan' && (
              <>
                <Form.Item
                  name="autoBanWindow"
                  label="访问时间"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={10}
                    max={86400}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="autoBanThreshold"
                  label="攻击次数"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={10000}
                    addonAfter="次"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="autoBanDuration"
                  label="封禁时间"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={0}
                    max={31536000}
                    addonAfter="秒（0为永久）"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="syncFirewall"
                  label="联动系统防火墙"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </>
            )}

            {activeModal === 'attackAlert' && (
              <>
                <Form.Item
                  name="windowSeconds"
                  label="统计窗口"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={10}
                    max={86400}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="threshold"
                  label="拦截次数阈值"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter="次"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="cooldownSeconds"
                  label="冷却时间"
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={30}
                    max={86400}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item name="channelIds" label="通知渠道">
                  <Select
                    mode="multiple"
                    allowClear
                    loading={channelsQuery.isLoading}
                    placeholder="留空则发送至全部已启用渠道"
                    options={(channelsQuery.data?.list ?? []).map((ch) => ({
                      value: ch.id,
                      label: `${ch.name} (${ch.kind})${ch.enabled ? '' : ' [已禁用]'}`,
                    }))}
                  />
                </Form.Item>
                <Divider orientation="left" plain>
                  定期攻击摘要报告
                </Divider>
                <Form.Item
                  name="digestEnabled"
                  label="启用定期摘要"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="digestFrequency" label="发送周期">
                  <Select
                    options={[
                      { label: '每日日报（近 24 小时）', value: 'daily' },
                      { label: '每周周报（近 7 天）', value: 'weekly' },
                    ]}
                  />
                </Form.Item>
                <Form.Item name="digestChannelIds" label="摘要通知渠道">
                  <Select
                    mode="multiple"
                    allowClear
                    loading={channelsQuery.isLoading}
                    placeholder="留空则复用上方告警通知渠道"
                    options={(channelsQuery.data?.list ?? []).map((ch) => ({
                      value: ch.id,
                      label: `${ch.name} (${ch.kind})${ch.enabled ? '' : ' [已禁用]'}`,
                    }))}
                  />
                </Form.Item>
                <Form.Item label="立即测试">
                  <Button
                    onClick={async () => {
                      try {
                        const res = await testWAFDigest();
                        message.success(`测试摘要已发送：${res.title}`);
                      } catch (e) {
                        message.error(
                          e instanceof Error ? e.message : '发送测试摘要失败',
                        );
                      }
                    }}
                  >
                    立即发送测试摘要
                  </Button>
                </Form.Item>
              </>
            )}

            {activeModal === 'apiProtect' && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item name="pathsText" label="API 路径前缀">
                  <Input.TextArea rows={3} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item name="windowSeconds" label="限流窗口">
                  <InputNumber
                    min={1}
                    max={3600}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item name="maxRequests" label="最大请求数">
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter="次"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item name="maxBodyKB" label="最大请求体">
                  <InputNumber
                    min={1}
                    max={102400}
                    addonAfter="KB"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="requireJSON"
                  label="强制 JSON"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="requiredHeader" label="必需请求头">
                  <Input style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {activeModal === 'spiderPool' && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="allowSearchBots"
                  label="放行搜索蜘蛛"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="allowedBotsText" label="允许的蜘蛛">
                  <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item name="blockedBotsText" label="拦截的蜘蛛">
                  <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {(activeModal === 'sqli' ||
              activeModal === 'xss' ||
              activeModal === 'upload') && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item name="responseHtml" label="响应内容 (HTML)">
                  <Input.TextArea
                    rows={12}
                    placeholder="留空则使用默认安全拦截页面 HTML"
                    style={{ fontFamily: MONO_FONT }}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'scanner' && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item name="scannerHeaderRegex" label="Header">
                  <Input.TextArea rows={3} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item name="scannerCookieRegex" label="Cookie">
                  <Input.TextArea rows={2} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item name="scannerArgsRegex" label="Args">
                  <Input.TextArea rows={3} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {activeModal === 'dirScan' && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item name="dirScanWindow" label="404 统计窗口">
                  <InputNumber
                    min={5}
                    max={3600}
                    addonAfter="秒"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item name="dirScanThreshold" label="404 触发阈值">
                  <InputNumber
                    min={3}
                    max={10000}
                    addonAfter="次"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'forbiddenWords' && (
              <>
                <Form.Item name="responseStatus" label="响应状态">
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="isRegex"
                  label="正则匹配"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="checkBody"
                  label="检测请求体"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="keywordsText" label="违禁词列表">
                  <Input.TextArea rows={5} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}
          </Form>
        )}
      </Modal>

      {/* 单 URL CC 添加规则子弹窗 */}
      <Modal
        open={singleAddOpen}
        title="添加单URL规则"
        okText="添加"
        cancelText="取消"
        onOk={async () => {
          const v = await singleAddForm.validateFields();
          setSingleURLRules((prev) => [
            ...prev,
            {
              path: v.path.trim(),
              maxRequests: v.maxRequests,
              windowSeconds: v.windowSeconds,
              action: 'block',
            },
          ]);
          setSingleAddOpen(false);
        }}
        onCancel={() => setSingleAddOpen(false)}
      >
        <Form
          form={singleAddForm}
          layout="horizontal"
          labelCol={{ flex: '96px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <Form.Item
            name="path"
            label="URL"
            rules={[
              { required: true, message: '请输入 URL 路径' },
              { pattern: /^\//, message: 'URL 须以 / 开头' },
            ]}
          >
            <Input placeholder="/api/login" style={{ fontFamily: MONO_FONT }} />
          </Form.Item>
          <Form.Item
            name="maxRequests"
            label="访问次数"
            rules={[{ required: true }]}
          >
            <InputNumber
              min={1}
              max={100000}
              addonAfter="次"
              style={{ width: '100%' }}
            />
          </Form.Item>
          <Form.Item
            name="windowSeconds"
            label="访问时间"
            rules={[{ required: true }]}
          >
            <InputNumber
              min={1}
              max={3600}
              addonAfter="秒"
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* URL 增强模式添加规则子弹窗 */}
      <Modal
        open={urlEnhAddOpen}
        title="添加URL规则"
        okText="添加"
        cancelText="取消"
        onOk={async () => {
          const v = await urlEnhAddForm.validateFields();
          setUrlEnhRules((prev) => [
            ...prev,
            {
              matchType: v.matchType,
              url: v.url.trim(),
              params: splitLines(v.paramsText || ''),
              verifyMode: v.verifyMode,
            },
          ]);
          setUrlEnhAddOpen(false);
        }}
        onCancel={() => setUrlEnhAddOpen(false)}
        width={560}
      >
        <Form
          form={urlEnhAddForm}
          layout="horizontal"
          labelCol={{ flex: '88px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <Form.Item label="类型" required style={{ marginBottom: 16 }}>
            <Flex gap={8}>
              <Form.Item name="matchType" noStyle rules={[{ required: true }]}>
                <Select
                  style={{ width: 132, flexShrink: 0 }}
                  options={[
                    { value: 'url', label: 'URL 匹配' },
                    { value: 'regex', label: '正则匹配' },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="url"
                noStyle
                rules={[{ required: true, message: '请输入 URL 或正则' }]}
              >
                <Input
                  placeholder="URL"
                  style={{ fontFamily: MONO_FONT, flex: 1 }}
                />
              </Form.Item>
            </Flex>
          </Form.Item>
          <Form.Item name="paramsText" label="参数值">
            <Input.TextArea
              rows={5}
              placeholder="默认为空参数,如需要填写多个参数一行一个"
              style={{ fontFamily: MONO_FONT }}
            />
          </Form.Item>
          <Form.Item
            name="verifyMode"
            label="验证方式"
            rules={[{ required: true }]}
          >
            <Select
              style={{ width: 160 }}
              options={[
                { value: 'js', label: '跳转验证' },
                { value: 'browser', label: '浏览器验证' },
                { value: 'human', label: '人机验证' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* URL 请求类型拦截添加规则子弹窗 */}
      <Modal
        open={urlMethodAddOpen}
        title="添加URL请求类型规则"
        okText="添加"
        cancelText="取消"
        onOk={async () => {
          const v = await urlMethodAddForm.validateFields();
          setUrlMethodRules((prev) => [
            ...prev,
            {
              mode: v.mode,
              url: v.url.trim(),
              methods: v.methods ?? [],
            },
          ]);
          setUrlMethodAddOpen(false);
        }}
        onCancel={() => setUrlMethodAddOpen(false)}
        width={600}
      >
        <Form
          form={urlMethodAddForm}
          layout="horizontal"
          labelCol={{ flex: '88px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <Form.Item label="类型" required style={{ marginBottom: 16 }}>
            <Flex gap={8}>
              <Form.Item name="mode" noStyle rules={[{ required: true }]}>
                <Select
                  style={{ width: 120, flexShrink: 0 }}
                  options={[
                    { value: 'block', label: '拦截' },
                    { value: 'allow_only', label: '只放行' },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="url"
                noStyle
                rules={[{ required: true, message: '请输入 URL，如 /uptime' }]}
              >
                <Input
                  placeholder="/uptime"
                  style={{ fontFamily: MONO_FONT, flex: 1 }}
                />
              </Form.Item>
            </Flex>
          </Form.Item>
          <Form.Item
            name="methods"
            label="请求类型"
            rules={[{ required: true, message: '请选择至少一个请求类型' }]}
            extra={
              <Space size={8} style={{ marginTop: 6 }}>
                <Button
                  size="small"
                  onClick={() =>
                    urlMethodAddForm.setFieldValue('methods', ALL_HTTP_METHODS)
                  }
                >
                  全选
                </Button>
                <Button
                  size="small"
                  onClick={() => urlMethodAddForm.setFieldValue('methods', [])}
                >
                  清空
                </Button>
              </Space>
            }
          >
            <Checkbox.Group options={ALL_HTTP_METHODS} />
          </Form.Item>
        </Form>
      </Modal>

      {/* 模拟攻击结果弹窗 */}
      <Modal
        open={!!simResult}
        title="WAF 模拟攻击自检结果"
        footer={<Button onClick={() => setSimResult(null)}>关闭</Button>}
        onCancel={() => setSimResult(null)}
        width={720}
      >
        {simResult && (
          <Space
            direction="vertical"
            size={SPACING.md}
            style={{ width: '100%' }}
          >
            <Alert
              type={simResult.wafEnabled ? 'info' : 'warning'}
              showIcon
              message={
                simResult.wafEnabled
                  ? `当前防火墙已开启（${simResult.mode === 'observe' ? '仅观察模式' : '拦截模式'}），以下为内置攻击样本检测结果：`
                  : '当前 WAF 防火墙总开关处于关闭状态，所有攻击样本均不会被拦截。'
              }
            />
            <Table
              size="small"
              rowKey="name"
              pagination={false}
              dataSource={simResult.results}
              columns={[
                { title: '测试项目', dataIndex: 'name', width: 150 },
                {
                  title: '模拟载荷',
                  dataIndex: 'payload',
                  render: (v: string) => (
                    <Typography.Text
                      style={{ fontFamily: MONO_FONT, fontSize: 12 }}
                    >
                      {v}
                    </Typography.Text>
                  ),
                },
                {
                  title: '检测结果',
                  width: 110,
                  render: (_, r) =>
                    r.hit ? (
                      <Tag color={r.effective ? 'success' : 'warning'}>
                        {r.effective ? '已拦截' : '仅观察'}
                      </Tag>
                    ) : (
                      <Tag color="error">未拦截</Tag>
                    ),
                },
              ]}
            />
          </Space>
        )}
      </Modal>

      {/* 导入配置弹窗 */}
      <Modal
        open={importOpen}
        title="导入 WAF 全局配置 (JSON)"
        okText="导入并应用"
        confirmLoading={importMutation.isPending}
        onOk={handleImportSubmit}
        onCancel={() => setImportOpen(false)}
        width={620}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          <input
            type="file"
            accept=".json,application/json"
            onChange={(e) => {
              const file = e.target.files?.[0];
              if (!file) return;
              void file.text().then((txt) => setImportText(txt));
            }}
          />
          <Input.TextArea
            rows={12}
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder="粘贴导出的 WAF 配置 JSON 或上方选择 .json 文件"
            style={{ fontFamily: MONO_FONT }}
          />
        </Space>
      </Modal>
    </Space>
  );
}

export function SiteWAFConfigModal({
  siteId,
  siteName,
  open,
  onClose,
}: {
  siteId?: string;
  siteName?: string;
  open: boolean;
  onClose: () => void;
}) {
  return (
    <Modal
      open={open && !!siteId}
      title={`网站防护设置 · ${siteName || ''}`}
      width={1140}
      footer={null}
      onCancel={onClose}
      destroyOnClose
      styles={{
        body: { maxHeight: '78vh', overflowY: 'auto', paddingTop: 12 },
      }}
    >
      {siteId ? <GlobalSettings siteId={siteId} siteName={siteName} /> : null}
    </Modal>
  );
}
