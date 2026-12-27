import { t as translate } from '../../i18n';
import {
  Navigate,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import { useEffect, useState } from 'react';
import { useSectionRefresh } from '../../hooks/useSectionRefresh';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import {
  listUsers,
  me,
  panelLoginAlertConfig,
  saveLanguage,
  savePanelLoginAlertConfig,
  saveSSOConfig,
  ssoConfig,
  totpStatus,
} from '../../api/auth';
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
import { usePluginList } from '../../api/plugin';
import {
  panelSettings,
  saveBasic,
  saveNetwork,
  savePanelMenus,
  type PanelSettings,
  type NetworkSettings,
} from '../../api/settings';
import { pages } from '../../layouts/menuItems';
import { useAuth, useIsAdmin } from '../../stores/auth';
import {
  getActiveNodeOrigin,
  LOCAL_NODE_ID,
  useNodeStore,
} from '../../stores/node';
import { updateNode } from '../../api/node';
import NodeAgentModal from '../../components/NodeAgentModal';
import { useTheme } from '../../stores/theme';
import { language, t } from '../../i18n';
import { LAYOUT } from '../../styles/tokens';
import BackupChannels from './BackupChannels';
import FileMaintenance from './FileMaintenance';
import PluginCredentialSettings from './PluginCredentialSettings';
import { SSOModal } from './SSOSettings';
import SectionTabs from '../../components/SectionTabs';
import AlertNotifications from './AlertNotifications';
import ApiTokensModal from './ApiTokensModal';
import McpPanel from './McpPanel';
import MenuVisibilityModal from './MenuVisibilityModal';
import PanelSSLModal from './PanelSSLModal';
import {
  formatUnauthSummary,
  parseUserAgentList,
  UnauthResponseModal,
  UserAgentModal,
} from './SecurityModals';
import TOTPModal from './TOTPModal';
import UsersModal from './UsersModal';
import OwnPasswordSetting from './OwnPasswordSetting';
import DirectoryPicker from '../file/DirectoryPicker';
import './settings.css';

type BasicDraft = {
  name: (typeof BASIC_FIELDS)[number];
  value: unknown;
}[];

const BASIC_FIELDS = [
  'alias',
  'idleMinutes',
  'siteRoot',
  'backupRoot',
  'geoIpSource',
] as const;

export default function SettingsPage() {
  const user = useAuth((state) => state.user);
  const { section } = useParams();
  const canAccessSettings =
    user?.role === 'admin' ||
    user?.permissions === '*' ||
    user?.permissions?.split(',').includes('settings');
  if (canAccessSettings) return <PanelSettingsPage />;
  if (!section) return <Navigate to="/settings/network" replace />;
  if (section !== 'network') return <RouteNotFound />;
  return (
    <SectionTabs
      activeKey="network"
      cardContent
      items={[
        {
          key: 'network',
          label: translate('ui.security_settings'),
          children: (
            <Form
              className="panel-settings-form"
              layout="horizontal"
              labelCol={{ flex: LAYOUT.formLabelWidth }}
              wrapperCol={{ flex: 1 }}
              colon={false}
            >
              <OwnPasswordSetting username={user?.username ?? ''} />
            </Form>
          ),
        },
      ]}
    />
  );
}

function PanelSettingsPage() {
  const [params] = useSearchParams();
  const { section, alertTab } = useParams();
  const currentUser = useAuth((s) => s.user);
  const isAdmin = useIsAdmin();
  const navigate = useNavigate();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const isLocalNode = activeNodeId === LOCAL_NODE_ID;
  const legacyAlert = params.get('alertTab');
  const { tab, loading, invalid, selectTab } = useRoutedTab(
    'settings',
    '/settings',
    section,
    isAdmin
      ? ['basic', 'network', 'backup', 'credentials', 'alerts', 'mcp']
      : ['basic', 'network', 'backup', 'alerts'],
    {
      keys: section === 'alerts' ? ['tab'] : ['tab', 'alertTab'],
      tab: params.get('tab'),
      suffix:
        params.get('tab') === 'alerts' &&
        legacyAlert &&
        ['rules', 'channels', 'logs', 'uptime'].includes(legacyAlert)
          ? `/${legacyAlert}`
          : undefined,
    },
  );
  const query = useQuery({
    queryKey: ['panel-settings', currentUser?.id, activeNodeId],
    queryFn: panelSettings,
  });
  useSectionRefresh(
    tab,
    tab === 'basic' || tab === 'network' ? query.refetch : undefined,
  );
  const totpQuery = useQuery({
    queryKey: ['panel-totp', activeNodeId],
    queryFn: totpStatus,
    enabled: isAdmin,
  });
  const ssoQuery = useQuery({
    queryKey: ['panel-sso', activeNodeId],
    queryFn: ssoConfig,
    enabled: isAdmin,
  });
  const loginAlertQuery = useQuery({
    queryKey: ['panel-login-alert', activeNodeId],
    queryFn: panelLoginAlertConfig,
    enabled: isAdmin,
  });
  const [loginAlertModalOpen, setLoginAlertModalOpen] = useState(false);
  const [loginAlertPendingEnable, setLoginAlertPendingEnable] = useState(false);
  const [loginAlertSaving, setLoginAlertSaving] = useState(false);
  const [loginAlertForm] = Form.useForm<{ channelIds: string[] }>();
  useEffect(() => {
    if (loginAlertModalOpen) {
      loginAlertForm.setFieldsValue({
        channelIds: loginAlertQuery.data?.channelIds ?? [],
      });
    }
  }, [loginAlertModalOpen, loginAlertQuery.data?.channelIds, loginAlertForm]);
  const alertChannelsQuery = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
    enabled: isAdmin && loginAlertModalOpen,
  });
  const client = useQueryClient();
  const { message, modal } = App.useApp();
  const [business, setBusiness] = useState(false);
  const [usersModalOpen, setUsersModalOpen] = useState(false);
  const [tokensModalOpen, setTokensModalOpen] = useState(false);
  const [menuModalOpen, setMenuModalOpen] = useState(false);
  const [menuSaving, setMenuSaving] = useState(false);
  const [sslOpen, setSSLOpen] = useState(false);
  const [totpModalMode, setTotpModalMode] = useState<
    'enable' | 'disable' | null
  >(null);
  const [ssoModal, setSsoModal] = useState<{
    open: boolean;
    initialEnabled?: boolean;
  }>({ open: false });
  const [ssoSaving, setSsoSaving] = useState(false);
  const [uaModalOpen, setUaModalOpen] = useState(false);
  const [unauthModalOpen, setUnauthModalOpen] = useState(false);
  const [nodeAgentOpen, setNodeAgentOpen] = useState(false);
  const [choosingDir, setChoosingDir] = useState<'siteRoot' | 'backupRoot'>();
  const [basicForm] = Form.useForm();
  const [networkForm] = Form.useForm();
  const languageChange = useMutation({
    mutationFn: saveLanguage,
    onSuccess: () => {
      const draft: BasicDraft = BASIC_FIELDS.filter((name) =>
        basicForm.isFieldTouched(name),
      ).map((name) => ({ name, value: basicForm.getFieldValue(name) }));
      if (draft.length > 0) {
        window.history.replaceState(
          { ...window.history.state, panelBasicDraft: draft },
          '',
        );
      }
      window.location.reload();
    },
  });
  useEffect(() => {
    const data = query.data;
    if (!data) return;
    // 后台刷新仅同步未编辑的字段，保留当前输入和焦点。
    if (tab === 'basic') {
      const { panelBasicDraft, ...historyState } = window.history.state ?? {};
      const draft = panelBasicDraft as BasicDraft | undefined;
      if (draft) {
        basicForm.setFields(
          draft.map((field) => ({ ...field, touched: true })),
        );
        window.history.replaceState(historyState, '');
      }
      basicForm.setFields(
        BASIC_FIELDS.filter((name) => !basicForm.isFieldTouched(name)).map(
          (name) => ({ name, value: data[name], touched: false }),
        ),
      );
    } else if (tab === 'network') {
      networkForm.setFields(
        (['port', 'entry', 'boundDomain'] as const)
          .filter((name) => !networkForm.isFieldTouched(name))
          .map((name) => ({ name, value: data[name], touched: false })),
      );
    }
  }, [basicForm, networkForm, query.data, tab]);
  const setUser = useAuth((s) => s.setUser);
  const { mode, setMode } = useTheme();
  const pluginsQuery = usePluginList();
  const usersQuery = useQuery({
    queryKey: ['panel-users', activeNodeId],
    queryFn: listUsers,
    enabled: isAdmin,
    retry: false,
  });
  async function save(job: () => Promise<PanelSettings>) {
    setBusiness(true);
    try {
      const data = await job();
      client.setQueryData(
        ['panel-settings', currentUser?.id, activeNodeId],
        data,
      );
      if (tab === 'basic') {
        basicForm.setFields(
          BASIC_FIELDS.map((name) => ({
            name,
            value: data[name],
            touched: false,
          })),
        );
      }
      if (isLocalNode) {
        setUser(await me());
      }
      void client.invalidateQueries({ queryKey: ['app-versions'] });
      void client.invalidateQueries({ queryKey: ['software-catalog'] });
      message.success(translate('ui.settings_saved_and_effective'));
    } finally {
      setBusiness(false);
    }
  }
  async function applyNetwork(values: NetworkSettings) {
    setBusiness(true);
    try {
      const result = await saveNetwork(values);
      if (result.loginRequired) {
        if (!isLocalNode) {
          let nextEndpoint = '';
          try {
            nextEndpoint = new URL(result.loginUrl).origin;
          } catch {
            // Keep empty if unparseable.
          }
          setSSLOpen(false);
          modal.confirm({
            title: translate('ui.node_remote_endpoint_changed_title'),
            content: translate(
              'ui.node_remote_endpoint_changed_desc',
              nextEndpoint || result.loginUrl,
            ),
            okText: nextEndpoint
              ? translate('ui.node_sync_endpoint_btn')
              : translate('ui.node_enter_center'),
            cancelText: translate('ui.close_2'),
            onOk: async () => {
              if (nextEndpoint) {
                await updateNode(activeNodeId, { endpoint: nextEndpoint });
                await client.invalidateQueries({ queryKey: ['panel-nodes'] });
                void message.success(translate('ui.node_endpoint_synced'));
              } else {
                navigate('/nodes');
              }
            },
          });
          return;
        }
        window.location.assign(result.loginUrl);
        return;
      }
      await query.refetch();
      setSSLOpen(false);
      void message.success(translate('ui.security_settings_saved'));
    } finally {
      setBusiness(false);
    }
  }
  if (invalid || (alertTab && section !== 'alerts'))
    return <RouteNotFound back="/settings" />;
  if (query.isPending || loading) return <Skeleton active />;
  if (query.isLoadingError)
    return (
      <Alert
        type="error"
        message={query.error.message}
        action={
          <Button onClick={() => void query.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  const data = query.data!;
  const menuLabelMap = new Map<string, string>([
    ...pages.map((p) => [p.key, p.label] as [string, string]),
    ...(pluginsQuery.data ?? [])
      .filter((p) => p.menu)
      .map((p) => [`/p/${p.id}`, p.menu!.title] as [string, string]),
  ]);
  const hiddenMenuLabels = (data.hiddenMenus ?? [])
    .map((key) => menuLabelMap.get(key) ?? key)
    .join('、');
  const menuSummaryText = [
    data.menuGroups?.length
      ? translate('ui.groups_configured', data.menuGroups.length)
      : '',
    hiddenMenuLabels ? translate('ui.hidden', hiddenMenuLabels) : '',
  ]
    .filter(Boolean)
    .join('；');
  async function updatePanelMenus(payload: {
    hiddenMenus: string[];
    menuOrder: string[];
    menuGroups: PanelSettings['menuGroups'];
  }) {
    setMenuSaving(true);
    try {
      const updated = await savePanelMenus(payload);
      client.setQueryData(
        ['panel-settings', currentUser?.id, activeNodeId],
        updated,
      );
      message.success(translate('ui.menu_settings_saved'));
      setMenuModalOpen(false);
    } finally {
      setMenuSaving(false);
    }
  }
  const formProps = {
    layout: 'horizontal' as const,
    className: 'panel-settings-form',
    labelWrap: true,
    colon: false,
    style: { maxWidth: LAYOUT.formMaxWidth },
  };
  return (
    <>
      <SectionTabs
        activeKey={tab}
        onChange={selectTab}
        cardContent={(key) => key !== 'mcp' && key !== 'backup'}
        items={[
          {
            key: 'basic',
            label: translate('ui.general_settings'),
            children: (
              <Form
                {...formProps}
                form={basicForm}
                initialValues={data}
                onFinish={(v) => void save(() => saveBasic(v))}
              >
                <Form.Item
                  label={translate('ui.panel_name')}
                  name="alias"
                  rules={[{ required: true, max: 32 }]}
                >
                  <Input maxLength={32} readOnly={!isAdmin} />
                </Form.Item>
                <Form.Item label={translate('ui.panel_theme')}>
                  <Select
                    aria-label={translate('ui.panel_theme')}
                    value={mode}
                    onChange={setMode}
                    options={[
                      { value: 'system', label: translate('ui.follow_system') },
                      { value: 'light', label: translate('ui.light') },
                      { value: 'dark', label: translate('ui.dark') },
                    ]}
                  />
                </Form.Item>
                <Form.Item label={translate('ui.panel_language')}>
                  <Select
                    aria-label={translate('ui.panel_language')}
                    value={language}
                    loading={languageChange.isPending}
                    disabled={languageChange.isPending}
                    onChange={(value) => languageChange.mutate(value)}
                    options={[
                      { value: 'zh-CN', label: translate('ui.message_2') },
                      {
                        value: 'en',
                        label: translate('ui.panel_language_english'),
                      },
                    ]}
                  />
                </Form.Item>
                <Form.Item
                  label={translate('ui.session_timeout')}
                  name="idleMinutes"
                  rules={[{ required: true }]}
                  getValueProps={(value: number) => ({ value: value / 60 })}
                  normalize={(value: number | null) =>
                    value == null ? value : Math.round(value * 60)
                  }
                  extra={translate(
                    'ui.requests_you_initiate_keep_the_session_active_background',
                  )}
                >
                  <InputNumber
                    readOnly={!isAdmin}
                    min={1}
                    max={168}
                    precision={0}
                    step={1}
                    addonAfter={translate('ui.hours_2')}
                  />
                </Form.Item>
                <Form.Item
                  label={translate('ui.ip_location_database')}
                  name="geoIpSource"
                  extra={
                    <>
                      {translate(
                        'ui.used_for_ip_location_and_waf_region_rules',
                      )}
                      <Typography.Link
                        href="https://www.cz88.net/geo-public"
                        target="_blank"
                        rel="noreferrer"
                      >
                        {translate('ui.cz88')}
                      </Typography.Link>
                      {translate(
                        'ui.and_is_synced_from_a_community_repository_on',
                      )}
                    </>
                  }
                >
                  <Select
                    style={{ width: '100%' }}
                    disabled={!isAdmin}
                    options={[
                      {
                        value: 'ip2region',
                        label: translate('ui.ip2region_default'),
                      },
                      {
                        value: 'qqwry',
                        label: translate('ui.cz88_qqwry_ipv4'),
                      },
                    ]}
                  />
                </Form.Item>
                <Form.Item
                  label={translate('ui.default_website_directory')}
                  required
                  extra={translate('ui.for_the_creation_of_a_new_website_the')}
                >
                  <Space.Compact style={{ width: '100%' }}>
                    <Form.Item
                      name="siteRoot"
                      noStyle
                      rules={[{ required: true }]}
                    >
                      <Input placeholder="/www/wwwroot" readOnly={!isAdmin} />
                    </Form.Item>
                    <Button
                      icon={<FolderOpenOutlined />}
                      disabled={!isAdmin}
                      aria-label={translate('ui.select_default_site_directory')}
                      onClick={() => setChoosingDir('siteRoot')}
                    />
                  </Space.Compact>
                </Form.Item>
                <Form.Item
                  label={translate('ui.default_backup_directory')}
                  required
                  extra={translate(
                    'ui.new_backups_are_saved_to_the_database_site',
                  )}
                >
                  <Space.Compact style={{ width: '100%' }}>
                    <Form.Item
                      name="backupRoot"
                      noStyle
                      rules={[{ required: true }]}
                    >
                      <Input placeholder="/www/backup" readOnly={!isAdmin} />
                    </Form.Item>
                    <Button
                      icon={<FolderOpenOutlined />}
                      disabled={!isAdmin}
                      aria-label={translate(
                        'ui.select_default_backup_directory',
                      )}
                      onClick={() => setChoosingDir('backupRoot')}
                    />
                  </Space.Compact>
                </Form.Item>
                <Form.Item label={translate('ui.panel_menu')}>
                  <Space.Compact style={{ width: '100%' }}>
                    <Input
                      value={menuSummaryText}
                      placeholder={translate(
                        'ui.default_layout_no_menu_hidden',
                      )}
                      readOnly
                      aria-label={translate('ui.panel_menu')}
                    />
                    <Button onClick={() => setMenuModalOpen(true)}>
                      {translate('ui.settings_2')}
                    </Button>
                  </Space.Compact>
                </Form.Item>
                {isAdmin && (
                  <Form.Item label=" ">
                    <Button type="primary" htmlType="submit" loading={business}>
                      {translate('ui.save_2')}
                    </Button>
                  </Form.Item>
                )}
              </Form>
            ),
          },
          {
            key: 'network',
            label: translate('ui.security_settings'),
            children: (
              <Form {...formProps} form={networkForm} initialValues={data}>
                <Form.Item label={translate('ui.panel_url')}>
                  <Typography.Text copyable className="panel-settings-address">
                    {
                      new URL(
                        `/${data.entry}`,
                        data.publicUrl || getActiveNodeOrigin(),
                      ).href
                    }
                  </Typography.Text>
                </Form.Item>
                {isAdmin && isLocalNode && (
                  <Form.Item label={translate('ui.node_agent_title')}>
                    <Space.Compact style={{ width: '100%' }}>
                      <Input
                        value={translate('ui.node_agent_settings_summary')}
                        readOnly
                        aria-label={translate('ui.node_agent_title')}
                      />
                      <Button onClick={() => setNodeAgentOpen(true)}>
                        {translate('ui.settings_2')}
                      </Button>
                    </Space.Compact>
                  </Form.Item>
                )}
                {isAdmin && (
                  <>
                    <Form.Item label={translate('ui.panel_accounts_2')}>
                      <Space.Compact style={{ width: '100%' }}>
                        <Input
                          value={
                            (usersQuery.data?.length ?? 0) > 1
                              ? t('ui.panel_accounts', usersQuery.data!.length)
                              : isLocalNode
                                ? (currentUser?.username ?? data.username)
                                : data.username
                          }
                          readOnly
                          aria-label={translate('ui.panel_accounts_2')}
                        />
                        <Button onClick={() => setUsersModalOpen(true)}>
                          {translate('ui.settings_2')}
                        </Button>
                      </Space.Compact>
                    </Form.Item>
                    <Form.Item label={translate('ui.panel_login_alert')}>
                      <Flex align="center" gap={12}>
                        <Switch
                          checked={!!loginAlertQuery.data?.enabled}
                          loading={
                            loginAlertQuery.isPending || loginAlertSaving
                          }
                          aria-label={translate('ui.panel_login_alert')}
                          onChange={async (checked) => {
                            if (checked) {
                              setLoginAlertPendingEnable(true);
                              setLoginAlertModalOpen(true);
                              return;
                            }
                            setLoginAlertSaving(true);
                            try {
                              const updated = await savePanelLoginAlertConfig({
                                enabled: false,
                                channelIds:
                                  loginAlertQuery.data?.channelIds ?? [],
                              });
                              client.setQueryData(
                                ['panel-login-alert', activeNodeId],
                                updated,
                              );
                              message.success(
                                translate('ui.panel_login_alert_disabled'),
                              );
                            } catch {
                              // 全局请求拦截器已弹出错误提示
                            } finally {
                              setLoginAlertSaving(false);
                            }
                          }}
                        />
                        {loginAlertQuery.data?.enabled && (
                          <Typography.Link
                            onClick={() => {
                              setLoginAlertPendingEnable(false);
                              setLoginAlertModalOpen(true);
                            }}
                          >
                            {translate('ui.settings_2')}
                          </Typography.Link>
                        )}
                      </Flex>
                    </Form.Item>
                  </>
                )}
                {!isAdmin && isLocalNode && (
                  <OwnPasswordSetting
                    username={currentUser?.username ?? data.username}
                  />
                )}
                {isAdmin && (
                  <>
                    <Form.Item
                      label={translate('ui.two_factor_authentication')}
                    >
                      <Switch
                        checked={!!totpQuery.data?.enabled}
                        loading={totpQuery.isPending}
                        aria-label={translate('ui.two_factor_authentication')}
                        onChange={(checked) =>
                          setTotpModalMode(checked ? 'enable' : 'disable')
                        }
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.single_sign_on')}>
                      <Flex align="center" gap={12}>
                        <Switch
                          checked={!!ssoQuery.data?.enabled}
                          loading={ssoQuery.isPending || ssoSaving}
                          aria-label={translate('ui.single_sign_on')}
                          onChange={async (checked) => {
                            const sso = ssoQuery.data;
                            if (!sso) {
                              setSsoModal({
                                open: true,
                                initialEnabled: checked,
                              });
                              return;
                            }
                            if (
                              checked &&
                              (!sso.pluginId ||
                                !sso.issuer ||
                                !sso.clientId ||
                                !sso.subject ||
                                !sso.secretSet)
                            ) {
                              setSsoModal({ open: true, initialEnabled: true });
                              return;
                            }
                            setSsoSaving(true);
                            try {
                              const updated = await saveSSOConfig({
                                enabled: checked,
                                pluginId: sso.pluginId,
                                issuer: sso.issuer,
                                clientId: sso.clientId,
                                subject: sso.subject,
                              });
                              client.setQueryData(
                                ['panel-sso', activeNodeId],
                                updated,
                              );
                              if (isLocalNode) {
                                void client.invalidateQueries({
                                  queryKey: ['panel-branding'],
                                });
                              }
                              message.success(
                                checked
                                  ? translate('ui.single_sign_on_enabled')
                                  : translate('ui.single_sign_on_disabled'),
                              );
                            } catch {
                              setSsoModal({
                                open: true,
                                initialEnabled: checked,
                              });
                            } finally {
                              setSsoSaving(false);
                            }
                          }}
                        />
                        {ssoQuery.data?.enabled && (
                          <Typography.Link
                            onClick={() => setSsoModal({ open: true })}
                          >
                            {translate('ui.settings_2')}
                          </Typography.Link>
                        )}
                      </Flex>
                    </Form.Item>
                    <Form.Item label={translate('ui.panel_port')} required>
                      <Space.Compact style={{ width: '100%' }}>
                        <Form.Item
                          name="port"
                          noStyle
                          rules={[
                            {
                              required: true,
                              type: 'integer',
                              min: 1,
                              max: 65535,
                            },
                          ]}
                        >
                          <InputNumber
                            style={{ flex: 1 }}
                            min={1}
                            max={65535}
                            precision={0}
                          />
                        </Form.Item>
                        <Button
                          loading={business}
                          onClick={() => {
                            void networkForm
                              .validateFields(['port'])
                              .then((v) => {
                                modal.confirm({
                                  title: translate('ui.change_panel_port'),
                                  content: translate(
                                    'ui.the_panel_will_be_re_heard_at_the',
                                  ),
                                  onOk: () =>
                                    applyNetwork({
                                      boundDomain: data.boundDomain,
                                      sslEnabled: data.sslEnabled,
                                      certificate: data.certificate,
                                      certificateId: data.certificateId,
                                      port: v.port,
                                      entry: data.entry,
                                    }),
                                });
                              })
                              .catch(() => {});
                          }}
                        >
                          {translate('ui.settings_2')}
                        </Button>
                      </Space.Compact>
                    </Form.Item>
                    <Form.Item label={translate('ui.login_path')} required>
                      <Space.Compact style={{ width: '100%' }}>
                        <Form.Item
                          name="entry"
                          noStyle
                          rules={[
                            {
                              required: true,
                              pattern: /^[a-zA-Z0-9]{5,}$/,
                              message: translate(
                                'ui.please_enter_at_least_5_bit_letters_or',
                              ),
                            },
                          ]}
                        >
                          <Input addonBefore="/" autoComplete="off" />
                        </Form.Item>
                        <Button
                          loading={business}
                          onClick={() => {
                            void networkForm
                              .validateFields(['entry'])
                              .then((v) => {
                                modal.confirm({
                                  title: translate('ui.change_panel_entrance'),
                                  content: translate(
                                    'ui.the_modifications_should_be_accompanied_by_a_new',
                                  ),
                                  onOk: () =>
                                    applyNetwork({
                                      boundDomain: data.boundDomain,
                                      sslEnabled: data.sslEnabled,
                                      certificate: data.certificate,
                                      certificateId: data.certificateId,
                                      port: data.port,
                                      entry: v.entry,
                                    }),
                                });
                              })
                              .catch(() => {});
                          }}
                        >
                          {translate('ui.settings_2')}
                        </Button>
                      </Space.Compact>
                    </Form.Item>
                    <Form.Item
                      label={translate('ui.bound_domain')}
                      extra={translate(
                        'ui.use_an_https_domain_name_to_separate_the',
                      )}
                    >
                      <Space.Compact style={{ width: '100%' }}>
                        <Form.Item name="boundDomain" noStyle>
                          <Input placeholder="panel.example.com" />
                        </Form.Item>
                        <Button
                          loading={business}
                          onClick={() => {
                            const nextDomain =
                              networkForm.getFieldValue('boundDomain') ?? '';
                            modal.confirm({
                              title: translate(
                                'ui.apply_binding_domain_name_settings',
                              ),
                              content: translate(
                                'ui.the_panel_access_entrance_will_be_switched_to',
                              ),
                              onOk: () =>
                                applyNetwork({
                                  boundDomain: nextDomain,
                                  sslEnabled: data.sslEnabled,
                                  certificate: data.certificate,
                                  certificateId: data.certificateId,
                                  port: data.port,
                                  entry: data.entry,
                                }),
                            });
                          }}
                        >
                          {translate('ui.settings_2')}
                        </Button>
                      </Space.Compact>
                    </Form.Item>
                    {(!!data.boundDomain || data.sslEnabled) && (
                      <Form.Item label={translate('ui.panel_tls')}>
                        <Flex align="center" gap={12}>
                          <Switch
                            checked={data.sslEnabled}
                            loading={business}
                            aria-label={translate('ui.panel_tls')}
                            onChange={(checked) => {
                              if (checked) {
                                setSSLOpen(true);
                                return;
                              }
                              modal.confirm({
                                title: translate('ui.close_panel_ssl'),
                                content: translate(
                                  'ui.after_closing_the_panel_will_be_accessed_using',
                                ),
                                onOk: () =>
                                  applyNetwork({
                                    boundDomain: data.boundDomain,
                                    sslEnabled: false,
                                    certificate: '',
                                    certificateId: '',
                                    port: data.port,
                                    entry: data.entry,
                                  }),
                              });
                            }}
                          />
                          {data.sslEnabled && (
                            <Typography.Link onClick={() => setSSLOpen(true)}>
                              {translate('ui.panel_ssl_configuration')}
                            </Typography.Link>
                          )}
                        </Flex>
                      </Form.Item>
                    )}
                    <Form.Item label={translate('ui.user_agent_limit')}>
                      <Flex align="center" gap={12}>
                        <Switch
                          checked={data.userAgentEnabled}
                          loading={business}
                          aria-label={translate('ui.user_agent_limit')}
                          onChange={(checked) => {
                            if (
                              checked &&
                              parseUserAgentList(data.userAgentAllow ?? '')
                                .length === 0
                            ) {
                              setUaModalOpen(true);
                              return;
                            }
                            void applyNetwork({
                              boundDomain: data.boundDomain,
                              sslEnabled: data.sslEnabled,
                              certificate: data.certificate,
                              certificateId: data.certificateId,
                              port: data.port,
                              entry: data.entry,
                              userAgentEnabled: checked,
                            });
                          }}
                        />
                        <Typography.Link onClick={() => setUaModalOpen(true)}>
                          {translate('ui.settings_2')}
                        </Typography.Link>
                      </Flex>
                    </Form.Item>
                    <Form.Item
                      label={translate('ui.uncertified_response_status')}
                    >
                      <Space.Compact style={{ width: '100%' }}>
                        <Input
                          readOnly
                          value={formatUnauthSummary(
                            data.unauthStatus,
                            data.unauthHtml,
                          )}
                          aria-label={translate(
                            'ui.uncertified_response_status',
                          )}
                        />
                        <Button onClick={() => setUnauthModalOpen(true)}>
                          {translate('ui.settings_2')}
                        </Button>
                      </Space.Compact>
                    </Form.Item>
                  </>
                )}
                <Form.Item
                  label={translate('ui.api_tokens')}
                  style={{ marginBottom: 0 }}
                >
                  <Space.Compact style={{ width: '100%' }}>
                    <Input
                      value={t('ui.authenticates_automated_openapi_requests')}
                      readOnly
                      aria-label={translate('ui.api_tokens')}
                    />
                    <Button onClick={() => setTokensModalOpen(true)}>
                      {translate('ui.settings_2')}
                    </Button>
                  </Space.Compact>
                </Form.Item>
                {isAdmin && isLocalNode && <FileMaintenance />}
              </Form>
            ),
          },
          {
            key: 'backup',
            label: translate('ui.backup_settings'),
            children: <BackupChannels />,
          },
          ...(isAdmin
            ? [
                {
                  key: 'credentials',
                  label: translate('ui.external_evidence'),
                  children: tab === 'credentials' && (
                    <PluginCredentialSettings />
                  ),
                },
              ]
            : []),
          {
            key: 'alerts',
            label: translate('ui.alerts'),
            children: <AlertNotifications active={tab === 'alerts'} />,
          },
          ...(isAdmin
            ? [
                {
                  key: 'mcp',
                  label: 'MCP',
                  children: tab === 'mcp' && (
                    <McpPanel publicUrl={data.publicUrl} />
                  ),
                },
              ]
            : []),
        ]}
      />
      <MenuVisibilityModal
        open={menuModalOpen}
        hiddenMenus={data.hiddenMenus ?? []}
        menuOrder={data.menuOrder ?? []}
        menuGroups={data.menuGroups ?? []}
        saving={menuSaving}
        onSave={updatePanelMenus}
        onClose={() => setMenuModalOpen(false)}
      />
      <UsersModal
        open={usersModalOpen}
        currentUsername={
          isLocalNode ? (currentUser?.username ?? data.username) : data.username
        }
        onClose={() => {
          setUsersModalOpen(false);
          void client.invalidateQueries({
            queryKey: ['panel-users', activeNodeId],
          });
        }}
      />
      {choosingDir && (
        <DirectoryPicker
          initialPath={
            basicForm.getFieldValue(choosingDir) ||
            (choosingDir === 'siteRoot' ? data.siteRoot : data.backupRoot) ||
            '/'
          }
          onSelect={(dir) => {
            basicForm.setFields([
              { name: choosingDir, value: dir, touched: true },
            ]);
            setChoosingDir(undefined);
          }}
          onClose={() => setChoosingDir(undefined)}
        />
      )}
      <ApiTokensModal
        open={tokensModalOpen}
        onClose={() => setTokensModalOpen(false)}
      />
      {sslOpen && (
        <PanelSSLModal
          settings={data}
          boundDomain={
            networkForm.getFieldValue('boundDomain')?.trim() ?? data.boundDomain
          }
          busy={business}
          onApply={applyNetwork}
          onClose={() => setSSLOpen(false)}
        />
      )}
      {isAdmin && totpModalMode && (
        <TOTPModal
          mode={totpModalMode}
          onSuccess={async () => {
            await Promise.all([
              totpQuery.refetch(),
              ...(isLocalNode
                ? [client.invalidateQueries({ queryKey: ['panel-branding'] })]
                : []),
            ]);
          }}
          onClose={() => setTotpModalMode(null)}
        />
      )}
      {isAdmin && (
        <SSOModal
          open={ssoModal.open}
          initialEnabled={ssoModal.initialEnabled}
          onClose={() => setSsoModal({ open: false })}
        />
      )}
      {uaModalOpen && (
        <UserAgentModal
          open
          userAgentEnabled={data.userAgentEnabled}
          userAgentAllow={data.userAgentAllow ?? ''}
          saving={business}
          onSave={async (values) => {
            await applyNetwork({
              userAgentEnabled: values.userAgentEnabled,
              userAgentAllow: values.userAgentAllow,
            });
            setUaModalOpen(false);
          }}
          onClose={() => setUaModalOpen(false)}
        />
      )}
      {unauthModalOpen && (
        <UnauthResponseModal
          open
          unauthStatus={data.unauthStatus}
          unauthHtml={data.unauthHtml ?? ''}
          saving={business}
          onSave={async (values) => {
            await applyNetwork({
              unauthStatus: values.unauthStatus,
              unauthHtml: values.unauthHtml,
            });
            setUnauthModalOpen(false);
          }}
          onClose={() => setUnauthModalOpen(false)}
        />
      )}
      {isAdmin && (
        <Modal
          title={translate('ui.panel_login_alert_settings')}
          open={loginAlertModalOpen}
          width={LAYOUT.modalWidth}
          confirmLoading={loginAlertSaving}
          onCancel={() => setLoginAlertModalOpen(false)}
          onOk={async () => {
            let values: { channelIds?: string[] };
            try {
              values = await loginAlertForm.validateFields();
            } catch {
              return;
            }
            setLoginAlertSaving(true);
            try {
              const updated = await savePanelLoginAlertConfig({
                enabled: loginAlertPendingEnable
                  ? true
                  : !!loginAlertQuery.data?.enabled,
                channelIds: values.channelIds ?? [],
              });
              client.setQueryData(['panel-login-alert', activeNodeId], updated);
              setLoginAlertModalOpen(false);
              message.success(
                loginAlertPendingEnable
                  ? translate('ui.panel_login_alert_enabled')
                  : translate('ui.panel_login_alert_channels_saved'),
              );
            } catch {
              // 全局请求拦截器已弹出错误提示
            } finally {
              setLoginAlertSaving(false);
            }
          }}
          okText={translate('ui.save_2')}
        >
          <Form
            form={loginAlertForm}
            layout="horizontal"
            labelCol={{ flex: '88px' }}
            wrapperCol={{ flex: 1 }}
          >
            <Form.Item
              name="channelIds"
              label={translate('ui.node_alerts_channels')}
              rules={[
                {
                  required: true,
                  type: 'array',
                  min: 1,
                  message: translate('ui.select_at_least_one_channel'),
                },
              ]}
              extra={translate('ui.panel_login_alert_extra')}
            >
              <Select
                mode="multiple"
                allowClear
                loading={alertChannelsQuery.isFetching}
                optionFilterProp="label"
                placeholder={translate('ui.select_alert_channels_placeholder')}
                options={(alertChannelsQuery.data?.list ?? []).map((ch) => ({
                  value: ch.id,
                  label: alertChannelOptionLabel(ch),
                }))}
              />
            </Form.Item>
          </Form>
        </Modal>
      )}
      {isAdmin && isLocalNode && (
        <NodeAgentModal
          open={nodeAgentOpen}
          onClose={() => setNodeAgentOpen(false)}
        />
      )}
    </>
  );
}
