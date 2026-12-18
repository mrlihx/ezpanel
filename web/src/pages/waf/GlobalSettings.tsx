import { t as translate } from '../../i18n';
import { alertChannelOptionLabel } from '../../api/alerts';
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
  Tooltip,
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
  saveWAFSiteStatus,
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
import TrustedProxiesModal from './TrustedProxiesModal';

type ModalKey =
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
  cc: translate('ui.set_up_the_cc_defense'),
  autoBan: translate('ui.set_up_a_strike_intercept'),
  attackAlert: translate('ui.set_up_an_assault_alarm'),
  singleURLCC: translate('ui.setup_single_url_cc_defense'),
  urlEnhanced: translate('ui.set_url_enhancement_mode'),
  challengeWhitelist: translate(
    'ui.create_a_white_list_for_machine_authentication',
  ),
  httpFilter: translate('ui.setup_http_request_filter'),
  urlTypeBlock: translate('ui.set_url_request_type_interception'),
  apiProtect: translate('ui.set_up_api_interface_defense'),
  spiderPool: translate('ui.set_spider_pool'),
  sqli: translate('ui.set_up_the_sql_defense'),
  xss: translate('ui.set_up_xss_defense'),
  upload: translate('ui.set_up_a_malicious_document_for_upload_defense'),
  scanner: translate('ui.set_up_a_malicious_scanner_defense'),
  dirScan: translate('ui.set_directory_scan_defense'),
  sensitiveReplace: translate('ui.set_sensitive_text_replace'),
  urlKeywords: translate('ui.set_url_keyword_interception'),
  forbiddenWords: translate('ui.set_a_forbidden_word_to_intercept'),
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
  { value: 200, label: translate('ui.200_regular_visits') },
  { value: 403, label: translate('ui.403_prohibition_of_access') },
  { value: 404, label: translate('ui.404_file_does_not_exist') },
  { value: 444, label: translate('ui.444_closed_connection') },
  { value: 500, label: translate('ui.500_internal_server_error') },
  { value: 502, label: translate('ui.502_error_gateway') },
  { value: 503, label: translate('ui.503_services_not_available') },
];

function splitLines(text: string): string[] {
  return (text || '')
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

const VERIFY_LABELS: Record<string, string> = {
  js: translate('ui.jump_authentication'),
  browser: translate('ui.browser_authentication'),
  human: translate('ui.human_machine_validation'),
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
            modeChanged: nextCfg.mode !== configQuery.data?.config.mode,
          })
        : saveWAFConfig(nextCfg),
    onSuccess: () => {
      message.success(
        isSiteMode
          ? translate(
              'ui.site_protection_configuration_saved_and_hotly_updated',
            )
          : translate('ui.waf_configuration_saved_and_hot_up'),
      );
      void queryClient.invalidateQueries({
        queryKey: isSiteMode ? ['waf-site-config', siteId] : ['waf-config'],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const siteStatusMutation = useMutation({
    mutationFn: (enabled: boolean) => saveWAFSiteStatus(siteId!, enabled),
    onSuccess: async () => {
      message.success(
        translate('ui.the_site_protection_status_has_been_updated'),
      );
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['waf-sites'] }),
        queryClient.invalidateQueries({
          queryKey: ['waf-site-config', siteId],
        }),
        queryClient.invalidateQueries({ queryKey: ['waf-overview'] }),
      ]);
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
        isSiteMode
          ? translate('ui.reconforming_to_global_settings')
          : translate('ui.default_waf_configuration_restored'),
      );
      void queryClient.invalidateQueries({
        queryKey: isSiteMode ? ['waf-site-config', siteId] : ['waf-config'],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const saveCDNMutation = useMutation({
    mutationFn: (enabled: boolean) => saveWAFSiteCDN(siteId!, { enabled }),
    onSuccess: (_, enabled) => {
      queryClient.setQueryData<typeof configQuery.data>(
        ['waf-site-config', siteId],
        (data) =>
          data && {
            ...data,
            config: {
              ...data.config,
              realIP: { ...data.config.realIP, enabled },
            },
          },
      );
      void message.success(translate('ui.site_cdn_protection_settings_saved'));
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
      message.success(
        translate('ui.ip_attribution_library_synchronization_successful'),
      );
    },
  });

  const importMutation = useMutation({
    mutationFn: (cfg: WAFGlobalConfig) => importWAFConfig(cfg),
    onSuccess: () => {
      message.success(
        translate(
          'ui.waf_configuration_import_has_been_successfully_and_hotly',
        ),
      );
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
          dirScanBanDuration: cfg.vulnDefense.dirScanBanDuration ?? 1800,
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
    patchAndSave((next) => {
      switch (activeModal) {
        case 'cc':
          next.ccWindowSeconds = v.ccWindowSeconds;
          next.ccMaxRequests = v.ccMaxRequests;
          next.ccBlockSeconds = v.ccBlockSeconds;
          next.ccURLLevel = !!v.ccURLLevel;
          next.ccSingleIPEnabled = !!v.ccSingleIPEnabled;
          next.ccDailyMaxRequests =
            v.ccDailyMaxRequests ?? next.ccDailyMaxRequests;
          next.ccDailyMaxTrafficMB =
            v.ccDailyMaxTrafficMB ?? next.ccDailyMaxTrafficMB;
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
            ...(isSiteMode
              ? {}
              : {
                  digestEnabled: !!v.digestEnabled,
                  digestFrequency:
                    v.digestFrequency === 'weekly' ? 'weekly' : 'daily',
                  digestChannelIds: v.digestChannelIds ?? [],
                }),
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
          next.vulnDefense.dirScanBanDuration = v.dirScanBanDuration ?? 1800;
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
    message.success(translate('ui.waf_configuration_exported'));
  }

  function handleImportSubmit() {
    try {
      const parsed = JSON.parse(importText) as WAFGlobalConfig;
      importMutation.mutate(parsed);
    } catch {
      message.error(
        translate('ui.json_format_is_invalid_check_import_contents'),
      );
    }
  }

  type FeatureRow = {
    key: string;
    modalKey?: Exclude<ModalKey, null>;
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
                  {translate('ui.settings_2')}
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
      {translate('ui.sync_ip_library')}
    </Button>
  );

  const ccFeatures: FeatureRow[] = [
    {
      key: 'cc',
      modalKey: 'cc',
      title: translate('ui.cc_defence'),
      desc: translate(
        'ui.maximum_in_seconds_once_trigger_the_blockade_sec',
        cfg.ccWindowSeconds,
        cfg.ccMaxRequests,
        cfg.ccBlockSeconds || 7200,
      ),
      checked: cfg.ccEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.ccEnabled = v;
        }),
    },
    {
      key: 'autoBan',
      modalKey: 'autoBan',
      title: translate('ui.number_of_attacks_intercepted'),
      desc: translate(
        'ui.hit_in_seconds_auto_enhancement_sec_444_closed',
        cfg.autoBanWindow,
        cfg.autoBanThreshold,
        cfg.autoBanDuration ?? 86400,
      ),
      checked: cfg.autoBanEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.autoBanEnabled = v;
        }),
    },
    {
      key: 'attackAlert',
      modalKey: 'attackAlert',
      title: translate('ui.attack_alert'),
      desc: translate(
        'ui.connect_to_panel_alarm_channel_within_seconds_sub',
        cfg.attackAlert.windowSeconds,
        cfg.attackAlert.threshold,
      ),
      checked: cfg.attackAlert.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.attackAlert.enabled = v;
        }),
    },
    {
      key: 'staticProtect',
      title: translate('ui.static_file_protection'),
      desc: translate('ui.the_static_file_after_opening_will_also_be'),
      checked: cfg.staticProtect.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.staticProtect.enabled = v;
        }),
    },
    {
      key: 'singleURLCC',
      modalKey: 'singleURLCC',
      title: translate('ui.single_url_cc_defence'),
      desc: translate(
        'ui.configured_a_separate_url_frequency_limit_rule',
        cfg.singleURLCC.rules?.length ?? 0,
      ),
      checked: cfg.singleURLCC.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.singleURLCC.enabled = v;
        }),
    },
    {
      key: 'urlEnhanced',
      modalKey: 'urlEnhanced',
      title: translate('ui.url_enhancement_mode'),
      desc: translate(
        'ui.configured_url_regularly_enhance_certification_rules',
        cfg.urlEnhanced.rules?.length ?? 0,
      ),
      checked: cfg.urlEnhanced.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlEnhanced.enabled = v;
        }),
    },
    {
      key: 'challengeWhitelist',
      modalKey: 'challengeWhitelist',
      title: translate('ui.white_list_for_machine_authentication'),
      desc: translate(
        'ui.configured_unverified_url_address',
        cfg.challengeWhitelist.paths?.length ?? 0,
      ),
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
      title: translate('ui.non_browser_intercept'),
      desc: translate(
        'ui.internal_real_browser_characterization_auto_leave_google_100',
      ),
      checked: cfg.nonBrowser.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.nonBrowser.enabled = v;
        }),
    },
    {
      key: 'httpFilter',
      modalKey: 'httpFilter',
      title: translate('ui.http_request_filter'),
      desc: translate('ui.verify_the_type_of_request_limit_on_the'),
      checked: cfg.httpFilter.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.httpFilter.enabled = v;
        }),
    },
    {
      key: 'geoBlockForeign',
      title: translate('ui.prohibition_of_visits_abroad'),
      desc: translate('ui.identification_of_external_ipv4_and_ipv6_by_panel'),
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
      title: translate('ui.prohibition_of_in_country_visits'),
      desc: translate(
        'ui.identification_of_mainland_china_by_panel_ip_belongs',
      ),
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
      title: translate('ui.url_request_type_interception'),
      desc: translate(
        'ui.intercept_or_release_specified_http_methods_according_to',
        cfg.urlTypeBlock.rules?.length ?? 0,
      ),
      checked: cfg.urlTypeBlock.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlTypeBlock.enabled = v;
        }),
    },
    {
      key: 'apiProtect',
      modalKey: 'apiProtect',
      title: translate('ui.api_interface_defence'),
      desc: translate('ui.perform_independent_flow_limits_for_api_path_json'),
      checked: cfg.apiProtect.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.apiProtect.enabled = v;
        }),
    },
    {
      key: 'spiderPool',
      modalKey: 'spiderPool',
      title: translate('ui.spider_pool'),
      desc: translate('ui.let_the_main_search_engine_spiders_stop_the'),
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
      title: translate('ui.sql_intrusion_defense'),
      desc: translate(
        'ui.detecting_url_parameters_and_sql_injecting_characters_in',
      ),
      checked: cfg.vulnDefense.sqliEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.sqliEnabled = v;
        }),
    },
    {
      key: 'xss',
      modalKey: 'xss',
      title: translate('ui.xss_defence'),
      desc: translate('ui.test_cross_site_script_labels_event_handlers_and'),
      checked: cfg.vulnDefense.xssEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.xssEnabled = v;
        }),
    },
    {
      key: 'rce',
      title: translate('ui.command_to_intercept'),
      desc: translate(
        'ui.intercept_shell_command_collage_php_hazard_function_and',
      ),
      checked: cfg.vulnDefense.rceEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.rceEnabled = v;
        }),
    },
    {
      key: 'sensitive',
      title: translate('ui.sensitive_information_detection'),
      desc: translate('ui.intercepting_sql_php_stacking_error_and_cell_phone'),
      checked: cfg.vulnDefense.sensitiveEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.sensitiveEnabled = v;
        }),
    },
    {
      key: 'upload',
      modalKey: 'upload',
      title: translate('ui.the_malicious_documents_are_uploaded_to_defense'),
      desc: translate(
        'ui.intercept_high_risk_dynamic_script_extensions_in_upload',
      ),
      checked: cfg.vulnDefense.uploadEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.uploadEnabled = v;
        }),
    },
    {
      key: 'customRules',
      title: translate('ui.custom_rule_interdiction'),
      desc: translate('ui.enable_custom_rules_from_the_protection_rules_page'),
      checked: cfg.vulnDefense.customRulesEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.customRulesEnabled = v;
        }),
    },
    {
      key: 'scanner',
      modalKey: 'scanner',
      title: translate('ui.malicious_scanner_defense'),
      desc: translate('ui.header_cookie_args'),
      checked: cfg.vulnDefense.scannerEnabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.vulnDefense.scannerEnabled = v;
        }),
    },
    {
      key: 'dirScan',
      modalKey: 'dirScan',
      title: translate('ui.directory_scan_defense'),
      desc: translate(
        'ui.single_ip_404_in_seconds_sub_trigger_catalog',
        cfg.vulnDefense.dirScanWindow,
        cfg.vulnDefense.dirScanThreshold,
      ),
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
      title: translate('ui.sensitive_text_replacements'),
      desc: translate(
        'ui.automatically_replace_sensitive_words_in_response_body_configured',
        cfg.sensitiveReplace.rules?.length ?? 0,
      ),
      checked: cfg.sensitiveReplace.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.sensitiveReplace.enabled = v;
        }),
    },
    {
      key: 'urlKeywords',
      modalKey: 'urlKeywords',
      title: translate('ui.url_keyword_interdiction'),
      desc: translate(
        'ui.intercept_url_request_containing_specified_keywords_articles',
        cfg.urlKeywords.keywords?.length ?? 0,
      ),
      checked: cfg.urlKeywords.enabled,
      onToggle: (v) =>
        patchAndSave((d) => {
          d.urlKeywords.enabled = v;
        }),
    },
    {
      key: 'forbiddenWords',
      modalKey: 'forbiddenWords',
      title: translate('ui.interdiction_of_prohibited_terms'),
      desc: translate(
        'ui.intercept_prohibited_words_in_url_and_post_forms',
        cfg.forbiddenWords.keywords?.length ?? 0,
      ),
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
                  ? translate(
                      'ui.protection_switch',
                      siteName || translate('ui.site'),
                    )
                  : translate('ui.waf_firewall_switches')}
              </Typography.Text>
              {isSiteMode && configQuery.data.inheritGlobal && (
                <Tag color="blue">
                  {translate('ui.configure_following_global')}
                </Tag>
              )}
              <Switch
                checked={cfg.enabled}
                loading={saveMutation.isPending || siteStatusMutation.isPending}
                onChange={(enabled) => {
                  if (isSiteMode) {
                    siteStatusMutation.mutate(enabled);
                  } else {
                    patchAndSave((d) => {
                      d.enabled = enabled;
                    });
                  }
                }}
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
                { value: 'block', label: translate('ui.blocking_mode') },
                { value: 'observe', label: translate('ui.monitoring_only') },
              ]}
            />
            <Tag color={engine.engineMounted ? 'success' : 'default'}>
              {engine.engineMounted
                ? translate('ui.engine_mounted')
                : translate('ui.unmounted_2')}
            </Tag>
            {isSiteMode && (
              <Tooltip
                title={translate(
                  'ui.use_waf_global_trusted_proxy_and_visitor_ip',
                )}
              >
                <Space size={8}>
                  {translate('ui.cdn_protection')}
                  <Switch
                    size="small"
                    aria-label={translate('ui.cdn_protection')}
                    checked={cfg.realIP.enabled}
                    disabled={!isAdmin}
                    loading={saveCDNMutation.isPending}
                    onChange={(enabled) => saveCDNMutation.mutate(enabled)}
                  />
                </Space>
              </Tooltip>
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
                    {translate('ui.trusted_proxies')}
                  </Button>
                )}
                <Button
                  icon={<Bug size={14} />}
                  loading={simulateMutation.isPending}
                  onClick={() => simulateMutation.mutate()}
                >
                  {translate('ui.simulation_attack')}
                </Button>
                <Button
                  icon={<Download size={14} />}
                  onClick={() => void handleExport()}
                >
                  {translate('ui.export_configuration')}
                </Button>
                <Button
                  icon={<Upload size={14} />}
                  onClick={() => setImportOpen(true)}
                >
                  {translate('ui.import_configuration')}
                </Button>
              </>
            )}
            <Popconfirm
              title={
                isSiteMode
                  ? translate(
                      'ui.confirm_recovery_is_consistent_with_global_waf_configuration',
                    )
                  : translate(
                      'ui.confirm_to_restore_the_default_waf_configuration',
                    )
              }
              description={
                isSiteMode
                  ? translate(
                      'ui.the_site_will_be_emptied_for_independent_coverage',
                    )
                  : translate(
                      'ui.this_resets_the_global_switch_rate_limiting_filters',
                    )
              }
              onConfirm={() => resetMutation.mutate()}
            >
              <Button danger icon={<RotateCcw size={14} />}>
                {isSiteMode
                  ? translate('ui.reconciling_with_global')
                  : translate('ui.restore_default_configuration')}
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
                <span>{translate('ui.c_protection_against_cc_attacks')}</span>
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
                <span>{translate('ui.access_filter')}</span>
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
                <span>{translate('ui.web_site_breach_defense')}</span>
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
                <span>{translate('ui.sensitive_words')}</span>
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
        title={
          activeModal
            ? MODAL_TITLES[activeModal]
            : translate('ui.rule_settings')
        }
        okText={translate('ui.save_settings')}
        confirmLoading={saveMutation.isPending}
        onOk={() => void handleSaveModal()}
        onCancel={() => setActiveModal(null)}
        width={modalWidth}
      >
        {activeModal === 'singleURLCC' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Flex justify="space-between" align="center">
              <Typography.Text type="secondary">
                {translate(
                  'ui.separate_access_controls_for_specified_url_paths_which',
                )}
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
                {translate('ui.add_2')}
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
                {
                  title: translate('ui.number_of_visits_2'),
                  dataIndex: 'maxRequests',
                  width: 100,
                },
                {
                  title: translate('ui.visits_2'),
                  dataIndex: 'windowSeconds',
                  width: 100,
                  render: (v: number) => translate('ui.sec_2', v),
                },
                {
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
                {translate(
                  'ui.execute_enhanced_person_browser_jump_validation_for_specified',
                )}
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
                {translate('ui.add_2')}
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
                  title: translate('ui.parameter_value'),
                  dataIndex: 'params',
                  render: (ps: string[]) =>
                    ps?.length ? (
                      ps.join(', ')
                    ) : (
                      <Tag>{translate('ui.empty_parameter')}</Tag>
                    ),
                },
                {
                  title: translate('ui.match_type'),
                  dataIndex: 'matchType',
                  width: 100,
                  render: (v: string) =>
                    v === 'regex'
                      ? translate('ui.regex_match')
                      : translate('ui.url_match'),
                },
                {
                  title: translate('ui.authentication_method'),
                  dataIndex: 'verifyMode',
                  width: 110,
                  render: (v: string) => VERIFY_LABELS[v] ?? v,
                },
                {
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
                {translate('ui.url_address')}
              </Typography.Text>
              <Input
                value={newWhitelistURL}
                onChange={(e) => setNewWhitelistURL(e.target.value)}
                placeholder={translate(
                  'ui.enter_an_unverified_url_address_e_g_api',
                )}
                style={{ fontFamily: MONO_FONT, flex: 1 }}
                onPressEnter={() => {
                  const val = newWhitelistURL.trim();
                  if (!val) return;
                  if (!val.startsWith('/')) {
                    message.warning(
                      translate('ui.the_url_path_must_start_with'),
                    );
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
                    message.warning(
                      translate('ui.the_url_path_must_start_with'),
                    );
                    return;
                  }
                  if (!whitelistPaths.includes(val)) {
                    setWhitelistPaths((prev) => [...prev, val]);
                  }
                  setNewWhitelistURL('');
                }}
              >
                {translate('ui.add_2')}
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
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
                label: translate('ui.request_type_filter'),
                children: (
                  <Table
                    size="small"
                    rowKey={(m) => m}
                    pagination={false}
                    scroll={{ y: 360 }}
                    dataSource={ALL_HTTP_METHODS}
                    columns={[
                      {
                        title: translate('ui.type_of_request'),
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
                        title: translate('ui.status_3'),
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
                label: translate('ui.request_header_filter'),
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
                        placeholder={translate('ui.header_name_e_g_user_agent')}
                        style={{ fontFamily: MONO_FONT, flex: 1 }}
                      />
                      <InputNumber
                        min={1}
                        max={1048576}
                        value={newHeaderLen}
                        onChange={(v) => setNewHeaderLen(v ?? 500)}
                        placeholder={translate('ui.length')}
                        addonAfter={translate('ui.bytes_2')}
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
                        {editingHeaderIdx !== null
                          ? translate('ui.save_2')
                          : translate('ui.add_2')}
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
                          title: translate('ui.waf_request_header'),
                          dataIndex: 'name',
                          render: (v: string) => (
                            <Typography.Text style={{ fontFamily: MONO_FONT }}>
                              {v}
                            </Typography.Text>
                          ),
                        },
                        {
                          title: translate('ui.length'),
                          dataIndex: 'maxLength',
                          width: 110,
                        },
                        {
                          title: translate('ui.actions_2'),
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
                                {translate('ui.edit_3')}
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
                                {translate('ui.delete_3')}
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
                label: translate('ui.request_number_filter'),
                children: (
                  <Form
                    layout="horizontal"
                    labelCol={{ flex: '180px' }}
                    wrapperCol={{ flex: 1 }}
                    colon={false}
                  >
                    <Form.Item
                      label={translate('ui.parsing_base64_encryption_string')}
                    >
                      <Switch
                        checked={httpDecodeBase64}
                        onChange={setHttpDecodeBase64}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.maximum_content')}>
                      <InputNumber
                        min={1024}
                        max={104857600}
                        value={httpMaxContentLength}
                        onChange={(v) => setHttpMaxContentLength(v ?? 800000)}
                        addonAfter={translate('ui.bytes_2')}
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.post_maximum_arguments')}>
                      <InputNumber
                        min={1}
                        max={100000}
                        value={httpMaxPostParams}
                        onChange={(v) => setHttpMaxPostParams(v ?? 8000)}
                        addonAfter={translate('ui.one')}
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.get_maximum_parameters')}>
                      <InputNumber
                        min={1}
                        max={100000}
                        value={httpMaxGetParams}
                        onChange={(v) => setHttpMaxGetParams(v ?? 1000)}
                        addonAfter={translate('ui.one')}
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
                {translate('ui.configures_the_type_of_http_request_that_is')}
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
                {translate('ui.add_2')}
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
                  title: translate('ui.type'),
                  dataIndex: 'mode',
                  width: 90,
                  render: (v: string) =>
                    v === 'allow_only' ? (
                      <Tag color="blue">{translate('ui.release_only')}</Tag>
                    ) : (
                      <Tag color="red">{translate('ui.blocked_2')}</Tag>
                    ),
                },
                {
                  title: translate('ui.type_of_request'),
                  dataIndex: 'methods',
                  render: (ms: string[]) => ms.join(', '),
                },
                {
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
                placeholder={translate('ui.sensitive_text')}
                style={{ flex: 1 }}
              />
              <Input
                value={newReplace}
                onChange={(e) => setNewReplace(e.target.value)}
                placeholder={translate('ui.replace_text_default')}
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
                {translate('ui.add_2')}
              </Button>
            </Flex>
            <Table
              size="small"
              rowKey={(r, i) => `${r.find}:${i}`}
              pagination={false}
              dataSource={replaceRules}
              columns={[
                { title: translate('ui.sensitive_text'), dataIndex: 'find' },
                { title: translate('ui.replace_text'), dataIndex: 'replace' },
                {
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
                placeholder={translate('ui.enter_url_keyword')}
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
                {translate('ui.add_2')}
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
                  title: translate('ui.actions_2'),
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
                      {translate('ui.delete_3')}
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
            {activeModal === 'cc' && (
              <>
                <Form.Item
                  name="ccWindowSeconds"
                  label={translate('ui.visits_2')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={3600}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccMaxRequests"
                  label={translate('ui.number_of_visits_2')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter={translate('ui.numbers_2')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccBlockSeconds"
                  label={translate('ui.block_time')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={31536000}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="ccURLLevel"
                  label={translate('ui.url_class_defence')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="ccSingleIPEnabled"
                  label={translate('ui.one_ip_defense')}
                  valuePropName="checked"
                  extra={translate(
                    'ui.count_the_number_and_traffic_of_each_ip',
                  )}
                >
                  <Switch />
                </Form.Item>
                {ccSingleIPEnabled && (
                  <>
                    <Form.Item
                      name="ccDailyMaxRequests"
                      label={translate('ui.maximum_number_of_visits_today')}
                      rules={[
                        { required: true },
                        {
                          type: 'number',
                          min: 5000,
                          message: translate(
                            'ui.the_default_maximum_access_cannot_be_set_below',
                          ),
                        },
                      ]}
                    >
                      <InputNumber
                        min={5000}
                        max={10000000}
                        addonAfter={translate('ui.numbers_2')}
                        style={{ width: '100%' }}
                      />
                    </Form.Item>
                    <Form.Item
                      name="ccDailyMaxTrafficMB"
                      label={translate('ui.the_biggest_traffic_today')}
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
                  label={translate('ui.access_authentication')}
                  extra={translate(
                    'ui.upon_opening_the_enhanced_authentication_will_be_implemented',
                  )}
                >
                  <Select
                    options={[
                      { value: 'off', label: translate('ui.close_2') },
                      {
                        value: 'browser',
                        label: translate('ui.browser_authentication'),
                      },
                      {
                        value: 'human',
                        label: translate('ui.human_machine_validation'),
                      },
                      {
                        value: 'js',
                        label: translate('ui.js_jump_authentication'),
                      },
                    ]}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'autoBan' && (
              <>
                <Form.Item
                  name="autoBanWindow"
                  label={translate('ui.visits_2')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={10}
                    max={86400}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="autoBanThreshold"
                  label={translate('ui.number_of_attacks')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={10000}
                    addonAfter={translate('ui.numbers_2')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="autoBanDuration"
                  label={translate('ui.ban_time')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={0}
                    max={31536000}
                    addonAfter={translate('ui.sec_0_is_permanent')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="syncFirewall"
                  label={translate('ui.commencing_system_firewall')}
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
                  label={translate('ui.statistical_window')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={10}
                    max={86400}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="threshold"
                  label={translate('ui.number_of_interception_thresholds')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter={translate('ui.numbers_2')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="cooldownSeconds"
                  label={translate('ui.cool_time')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={30}
                    max={86400}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="channelIds"
                  label={translate('ui.channel_of_notification')}
                >
                  <Select
                    mode="multiple"
                    allowClear
                    loading={channelsQuery.isLoading}
                    placeholder={translate(
                      'ui.empty_send_to_all_enabled_channels',
                    )}
                    options={(channelsQuery.data?.list ?? []).map((ch) => ({
                      value: ch.id,
                      label: alertChannelOptionLabel(ch),
                    }))}
                  />
                </Form.Item>
                {!isSiteMode && (
                  <>
                    <Divider orientation="left" plain>
                      {translate('ui.summary_report_on_regular_attacks')}
                    </Divider>
                    <Form.Item
                      name="digestEnabled"
                      label={translate('ui.enable_periodic_summary')}
                      valuePropName="checked"
                    >
                      <Switch />
                    </Form.Item>
                    <Form.Item
                      name="digestFrequency"
                      label={translate('ui.sending_cycle')}
                    >
                      <Select
                        options={[
                          {
                            label: translate(
                              'ui.daily_newspaper_nearly_24_hours',
                            ),
                            value: 'daily',
                          },
                          {
                            label: translate(
                              'ui.weekly_newspaper_nearly_7_days',
                            ),
                            value: 'weekly',
                          },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item
                      name="digestChannelIds"
                      label={translate('ui.summary_channels_of_notification')}
                    >
                      <Select
                        mode="multiple"
                        allowClear
                        loading={channelsQuery.isLoading}
                        placeholder={translate(
                          'ui.leave_the_blanks_and_return_to_the_top',
                        )}
                        options={(channelsQuery.data?.list ?? []).map((ch) => ({
                          value: ch.id,
                          label: `${ch.name} (${ch.kind})${ch.enabled ? '' : translate('ui.disabled')}`,
                        }))}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.test_now')}>
                      <Button
                        onClick={async () => {
                          try {
                            const res = await testWAFDigest();
                            message.success(
                              translate('ui.test_summary_sent', res.title),
                            );
                          } catch (e) {
                            message.error(
                              e instanceof Error
                                ? e.message
                                : translate(
                                    'ui.could_not_send_the_test_summary',
                                  ),
                            );
                          }
                        }}
                      >
                        {translate('ui.send_test_summary_immediately')}
                      </Button>
                    </Form.Item>
                  </>
                )}
              </>
            )}

            {activeModal === 'apiProtect' && (
              <>
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="pathsText"
                  label={translate('ui.api_path_prefix')}
                >
                  <Input.TextArea rows={3} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item
                  name="windowSeconds"
                  label={translate('ui.limited_window')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={3600}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="maxRequests"
                  label={translate('ui.maximum_number_of_requests')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={100000}
                    addonAfter={translate('ui.numbers_2')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="maxBodyKB"
                  label={translate('ui.max_request')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={1}
                    max={102400}
                    addonAfter="KB"
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="requireJSON"
                  label={translate('ui.force_json')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="requiredHeader"
                  label={translate('ui.required_header')}
                >
                  <Input style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {activeModal === 'spiderPool' && (
              <>
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="allowSearchBots"
                  label={translate('ui.let_s_search_for_spiders')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="allowedBotsText"
                  label={translate('ui.allowed_spiders')}
                >
                  <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
                <Form.Item
                  name="blockedBotsText"
                  label={translate('ui.the_intercepted_spider')}
                >
                  <Input.TextArea rows={4} style={{ fontFamily: MONO_FONT }} />
                </Form.Item>
              </>
            )}

            {(activeModal === 'sqli' ||
              activeModal === 'xss' ||
              activeModal === 'upload') && (
              <>
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="responseHtml"
                  label={translate('ui.response_to_content_html')}
                >
                  <Input.TextArea
                    rows={12}
                    placeholder={translate(
                      'ui.leave_empty_and_use_the_default_security_intercept',
                    )}
                    style={{ fontFamily: MONO_FONT }}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'scanner' && (
              <>
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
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
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="dirScanWindow"
                  label={translate('ui.404_statistical_windows')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={5}
                    max={3600}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="dirScanThreshold"
                  label={translate('ui.404_trigger_threshold')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={3}
                    max={10000}
                    addonAfter={translate('ui.numbers_2')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
                <Form.Item
                  name="dirScanBanDuration"
                  label={translate('ui.ban_time')}
                  rules={[{ required: true }]}
                >
                  <InputNumber
                    min={0}
                    max={2592000}
                    addonAfter={translate('ui.sec_3')}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
              </>
            )}

            {activeModal === 'forbiddenWords' && (
              <>
                <Form.Item
                  name="responseStatus"
                  label={translate('ui.response_status')}
                >
                  <Select options={RESPONSE_STATUS_OPTIONS} />
                </Form.Item>
                <Form.Item
                  name="isRegex"
                  label={translate('ui.regex_match')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="checkBody"
                  label={translate('ui.test_request')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="keywordsText"
                  label={translate('ui.list_of_forbidden_words')}
                >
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
        title={translate('ui.add_a_unit_url_rule')}
        okText={translate('ui.add_2')}
        cancelText={translate('ui.cancel_2')}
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
              { required: true, message: translate('ui.enter_url_path') },
              { pattern: /^\//, message: translate('ui.url_shall_start_with') },
            ]}
          >
            <Input placeholder="/api/login" style={{ fontFamily: MONO_FONT }} />
          </Form.Item>
          <Form.Item
            name="maxRequests"
            label={translate('ui.number_of_visits_2')}
            rules={[{ required: true }]}
          >
            <InputNumber
              min={1}
              max={100000}
              addonAfter={translate('ui.numbers_2')}
              style={{ width: '100%' }}
            />
          </Form.Item>
          <Form.Item
            name="windowSeconds"
            label={translate('ui.visits_2')}
            rules={[{ required: true }]}
          >
            <InputNumber
              min={1}
              max={3600}
              addonAfter={translate('ui.sec_3')}
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* URL 增强模式添加规则子弹窗 */}
      <Modal
        open={urlEnhAddOpen}
        title={translate('ui.add_url_rule')}
        okText={translate('ui.add_2')}
        cancelText={translate('ui.cancel_2')}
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
          <Form.Item
            label={translate('ui.type')}
            required
            style={{ marginBottom: 16 }}
          >
            <Flex gap={8}>
              <Form.Item name="matchType" noStyle rules={[{ required: true }]}>
                <Select
                  style={{ width: 132, flexShrink: 0 }}
                  options={[
                    { value: 'url', label: translate('ui.url_match') },
                    { value: 'regex', label: translate('ui.regex_match') },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="url"
                noStyle
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_a_url_or_regular'),
                  },
                ]}
              >
                <Input
                  placeholder="URL"
                  style={{ fontFamily: MONO_FONT, flex: 1 }}
                />
              </Form.Item>
            </Flex>
          </Form.Item>
          <Form.Item name="paramsText" label={translate('ui.parameter_value')}>
            <Input.TextArea
              rows={5}
              placeholder={translate(
                'ui.default_is_empty_if_multiple_arguments_need_to',
              )}
              style={{ fontFamily: MONO_FONT }}
            />
          </Form.Item>
          <Form.Item
            name="verifyMode"
            label={translate('ui.authentication_method')}
            rules={[{ required: true }]}
          >
            <Select
              style={{ width: 160 }}
              options={[
                { value: 'js', label: translate('ui.jump_authentication') },
                {
                  value: 'browser',
                  label: translate('ui.browser_authentication'),
                },
                {
                  value: 'human',
                  label: translate('ui.human_machine_validation'),
                },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* URL 请求类型拦截添加规则子弹窗 */}
      <Modal
        open={urlMethodAddOpen}
        title={translate('ui.add_url_type_rule')}
        okText={translate('ui.add_2')}
        cancelText={translate('ui.cancel_2')}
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
          <Form.Item
            label={translate('ui.type')}
            required
            style={{ marginBottom: 16 }}
          >
            <Flex gap={8}>
              <Form.Item name="mode" noStyle rules={[{ required: true }]}>
                <Select
                  style={{ width: 120, flexShrink: 0 }}
                  options={[
                    { value: 'block', label: translate('ui.blocked_2') },
                    {
                      value: 'allow_only',
                      label: translate('ui.release_only'),
                    },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="url"
                noStyle
                rules={[
                  {
                    required: true,
                    message: translate('ui.enter_url_e_g_uptime'),
                  },
                ]}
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
            label={translate('ui.type_of_request')}
            rules={[
              {
                required: true,
                message: translate(
                  'ui.please_select_at_least_one_type_of_request',
                ),
              },
            ]}
            extra={
              <Space size={8} style={{ marginTop: 6 }}>
                <Button
                  size="small"
                  onClick={() =>
                    urlMethodAddForm.setFieldValue('methods', ALL_HTTP_METHODS)
                  }
                >
                  {translate('ui.select_all')}
                </Button>
                <Button
                  size="small"
                  onClick={() => urlMethodAddForm.setFieldValue('methods', [])}
                >
                  {translate('ui.clear_3')}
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
        title={translate('ui.waf_simulated_self_inspection_of_attack')}
        footer={
          <Button onClick={() => setSimResult(null)}>
            {translate('ui.close_2')}
          </Button>
        }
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
                  ? translate(
                      'ui.the_firewall_is_on_in_mode_results_for',
                      simResult.mode === 'observe'
                        ? translate('ui.monitoring_only')
                        : translate('ui.blocking_mode'),
                    )
                  : translate(
                      'ui.currently_the_waf_firewall_switch_is_closed_and',
                    )
              }
            />
            <Table
              size="small"
              rowKey="name"
              pagination={false}
              dataSource={simResult.results}
              columns={[
                {
                  title: translate('ui.test_project'),
                  dataIndex: 'name',
                  width: 150,
                },
                {
                  title: translate('ui.simulation_load'),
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
                  title: translate('ui.test_results'),
                  width: 110,
                  render: (_, r) =>
                    r.hit ? (
                      <Tag color={r.effective ? 'success' : 'warning'}>
                        {r.effective
                          ? translate('ui.intercepted')
                          : translate('ui.observe_only')}
                      </Tag>
                    ) : (
                      <Tag color="error">{translate('ui.allowed')}</Tag>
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
        title={translate('ui.import_waf_global_configuration_json')}
        okText={translate('ui.import_and_apply')}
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
            placeholder={translate(
              'ui.paste_exported_waf_configuration_json_or_top_select',
            )}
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
      title={translate('ui.website_protection_settings', siteName || '')}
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
