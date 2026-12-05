import { t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Grid,
  Modal,
  Select,
  Space,
  Spin,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import {
  saveWebsiteDefaultPage,
  saveWebsiteDefaultSite,
  saveWebsiteTLSProtocols,
  websiteAdvanced,
  type DefaultPageKind,
} from '../../api/website';
import { phpCLI, setDefaultPHPCLI } from '../../api/php';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));

const pageTabItems: { key: DefaultPageKind; label: string; desc: string }[] = [
  {
    key: 'index',
    label: translate('ui.new_web_default_page'),
    desc: translate(
      'ui.the_default_template_that_automatically_contains_the_root',
    ),
  },
  {
    key: '404',
    label: translate('ui.404_error_page'),
    desc: translate('ui.the_default_error_page_displayed_on_the_access'),
  },
  {
    key: 'not_found',
    label: translate('ui.website_does_not_exist'),
    desc: translate('ui.when_no_default_site_is_set_access_to'),
  },
  {
    key: 'stopped',
    label: translate('ui.website_disable_page'),
    desc: translate('ui.the_alert_page_http_503_displayed_on_accessing'),
  },
];

const tlsOptions = [
  { label: 'TLSv1', value: 'TLSv1' },
  { label: 'TLSv1.1', value: 'TLSv1.1' },
  { label: translate('ui.tlsv1_2_recommended'), value: 'TLSv1.2' },
  { label: translate('ui.tlsv1_3_recommended'), value: 'TLSv1.3' },
];

export default function WebsiteAdvancedModal({
  onClose,
}: {
  onClose: () => void;
}) {
  const { message, modal } = App.useApp();
  const navigate = useNavigate();
  const client = useQueryClient();
  const screens = Grid.useBreakpoint();
  const [menu, setMenu] = useState('pages');
  const [pageKind, setPageKind] = useState<DefaultPageKind>('index');
  const [pageDrafts, setPageDrafts] = useState<
    Partial<Record<DefaultPageKind, string>>
  >({});
  const [defaultSite, setDefaultSite] = useState<string>();
  const [tls, setTls] = useState<string[]>();
  const [cliId, setCliId] = useState<string>();
  const [saving, setSaving] = useState(false);

  const advanced = useQuery({
    queryKey: ['website-advanced'],
    queryFn: websiteAdvanced,
  });
  const cli = useQuery({
    queryKey: ['php-cli'],
    queryFn: phpCLI,
  });

  const defaultSiteValue = defaultSite ?? advanced.data?.defaultSiteId ?? '';
  const cliValue = cliId ?? cli.data?.defaultId ?? undefined;
  const currentPageContent =
    pageDrafts[pageKind] ?? advanced.data?.pages[pageKind] ?? '';
  const currentPageMeta =
    pageTabItems.find((item) => item.key === pageKind) ?? pageTabItems[0];

  async function handleSavePage(reset = false) {
    setSaving(true);
    try {
      const res = await saveWebsiteDefaultPage(
        pageKind,
        reset ? '' : currentPageContent,
        reset,
      );
      setPageDrafts((prev) => ({ ...prev, [pageKind]: res.content }));
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        reset
          ? translate('ui.default_page_template_restored')
          : translate('ui.default_page_saved'),
      );
    } finally {
      setSaving(false);
    }
  }

  async function handleSaveDefaultSite() {
    setSaving(true);
    try {
      await saveWebsiteDefaultSite(defaultSiteValue);
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        defaultSiteValue
          ? translate('ui.default_site_set_and_reload_openretty')
          : translate(
              'ui.default_site_cancelled_unbound_domain_access_443_will',
            ),
      );
    } finally {
      setSaving(false);
    }
  }

  async function handleSaveCLI() {
    if (!cliValue) return;
    setSaving(true);
    try {
      const next = await setDefaultPHPCLI(cliValue);
      client.setQueryData(['php-cli'], next);
      const picked = next.installed.find((item) => item.id === cliValue);
      void message.success(
        translate(
          'ui.the_system_default_php_cli_has_been_switched',
          picked ? `PHP-${picked.branch}` : cliValue,
        ),
      );
    } finally {
      setSaving(false);
    }
  }

  async function handleSaveTLS() {
    const selected = tls ??
      advanced.data?.tlsProtocols ?? ['TLSv1.2', 'TLSv1.3'];
    if (selected.length === 0) {
      void message.warning(
        translate('ui.please_select_at_least_one_tls_protocol_version'),
      );
      return;
    }
    setSaving(true);
    try {
      await saveWebsiteTLSProtocols(selected);
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        translate('ui.global_tls_protocol_saved_and_reloaded_all_ssl'),
      );
    } finally {
      setSaving(false);
    }
  }

  const tlsValue = tls ?? advanced.data?.tlsProtocols ?? ['TLSv1.2', 'TLSv1.3'];
  const hasWeakTLS = tlsValue.includes('TLSv1') || tlsValue.includes('TLSv1.1');

  return (
    <Modal
      open
      centered
      title={translate('ui.advanced_settings')}
      width={960}
      styles={{
        body: {
          height: screens.md ? 520 : undefined,
          maxHeight: screens.md ? 520 : '72dvh',
          overflowY: 'auto',
        },
      }}
      footer={null}
      maskClosable={false}
      onCancel={onClose}
      destroyOnHidden
    >
      <Tabs
        tabPosition={screens.md ? 'left' : 'top'}
        activeKey={menu}
        onChange={setMenu}
        items={[
          {
            key: 'pages',
            label: translate('ui.modify_default_page'),
            children: (
              <Space
                direction="vertical"
                size="middle"
                style={{ width: '100%' }}
              >
                <Tabs
                  type="card"
                  size="small"
                  activeKey={pageKind}
                  onChange={(key) => setPageKind(key as DefaultPageKind)}
                  items={pageTabItems.map((item) => ({
                    key: item.key,
                    label: item.label,
                  }))}
                  style={{ marginBottom: 0 }}
                />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {currentPageMeta.desc}
                </Typography.Text>
                <div style={{ height: 340 }}>
                  {advanced.isPending ? (
                    <Spin />
                  ) : (
                    <Suspense fallback={<Spin />}>
                      <CodeEditor
                        path={`default-page-${pageKind}.html`}
                        value={currentPageContent}
                        onChange={(value) =>
                          setPageDrafts((prev) => ({
                            ...prev,
                            [pageKind]: value,
                          }))
                        }
                      />
                    </Suspense>
                  )}
                </div>
                <Space>
                  <Button
                    type="primary"
                    loading={saving}
                    onClick={() => void handleSavePage(false)}
                  >
                    {translate('ui.save_2')}
                  </Button>
                  <Button
                    disabled={saving}
                    onClick={() =>
                      modal.confirm({
                        title: translate(
                          'ui.restore_as_default_template_for_the_system',
                          currentPageMeta.label,
                        ),
                        onOk: () => handleSavePage(true),
                      })
                    }
                  >
                    {translate('ui.restore_default')}
                  </Button>
                </Space>
              </Space>
            ),
          },
          {
            key: 'default-site',
            label: translate('ui.default_site'),
            children: (
              <Space
                direction="vertical"
                size="middle"
                style={{ width: '100%' }}
              >
                <Alert
                  type="info"
                  showIcon
                  message={translate(
                    'ui.all_unbound_domain_names_and_server_ips_will',
                  )}
                  description={translate(
                    'ui.when_the_default_site_is_not_set_the',
                  )}
                />
                <Space align="center" wrap>
                  <Typography.Text>
                    {translate('ui.default_site_2')}
                  </Typography.Text>
                  <Select
                    style={{ width: 320, maxWidth: '100%' }}
                    loading={advanced.isPending}
                    value={defaultSiteValue}
                    onChange={setDefaultSite}
                    options={[
                      {
                        value: '',
                        label: translate(
                          'ui.no_default_site_set_recommended_detachment',
                        ),
                      },
                      ...(advanced.data?.sites ?? []).map((site) => ({
                        value: site.id,
                        disabled: !site.enabled,
                        label: `${site.name}${!site.enabled ? translate('ui.disable_4') : site.sslEnabled ? translate('ui.including_ssl') : ''}`,
                      })),
                    ]}
                  />
                </Space>
                <Button
                  type="primary"
                  loading={saving}
                  onClick={() => void handleSaveDefaultSite()}
                >
                  {translate('ui.save_2')}
                </Button>
              </Space>
            ),
          },
          {
            key: 'php-cli',
            label: translate('ui.php_command_line_version'),
            children: (
              <Space
                direction="vertical"
                size="middle"
                style={{ width: '100%' }}
              >
                <Alert
                  type="info"
                  showIcon
                  message={translate(
                    'ui.sets_the_version_of_php_that_the_host',
                  )}
                  description={translate(
                    'ui.when_running_a_php_command_in_a_terminal',
                  )}
                />
                {cli.isPending ? (
                  <Spin />
                ) : cli.isError ? (
                  <Alert
                    type="error"
                    showIcon
                    message={cli.error.message}
                    action={
                      <Button onClick={() => void cli.refetch()}>
                        {translate('ui.retest')}
                      </Button>
                    }
                  />
                ) : !cli.data.installed.length ? (
                  <ApplicationInstallGuide
                    name="PHP"
                    install={() => void navigate('/apps/web')}
                    onDetect={() => void cli.refetch()}
                  />
                ) : (
                  <>
                    <Space align="center" wrap>
                      <Typography.Text>
                        {translate('ui.default_cli_version')}
                      </Typography.Text>
                      <Select
                        style={{ width: 260, maxWidth: '100%' }}
                        value={cliValue}
                        onChange={setCliId}
                        options={cli.data.installed.map((item) => ({
                          value: item.id,
                          label: `PHP-${item.branch}${item.version ? ` (${item.version})` : ''} · ${item.command}`,
                        }))}
                      />
                    </Space>
                    <Space size={[6, 6]} wrap>
                      <Typography.Text type="secondary">
                        {translate('ui.independent_commands_installed')}
                      </Typography.Text>
                      {cli.data.installed.map((item) => (
                        <Tag
                          key={item.id}
                          color={
                            item.id === cli.data.defaultId ? 'blue' : 'default'
                          }
                        >
                          {item.command}
                          {item.id === cli.data.defaultId
                            ? translate('ui.default_2')
                            : ''}
                        </Tag>
                      ))}
                    </Space>
                    <Button
                      type="primary"
                      loading={saving}
                      disabled={!cliValue}
                      onClick={() => void handleSaveCLI()}
                    >
                      {translate('ui.save_2')}
                    </Button>
                  </>
                )}
              </Space>
            ),
          },
          {
            key: 'tls',
            label: translate('ui.tls_settings'),
            children: (
              <Space
                direction="vertical"
                size="middle"
                style={{ width: '100%' }}
              >
                <Typography.Text type="secondary">
                  {translate(
                    'ui.global_controls_all_available_tls_versions_of_the',
                  )}
                </Typography.Text>
                <Checkbox.Group
                  options={tlsOptions}
                  value={tlsValue}
                  onChange={(values) => setTls(values as string[])}
                />
                {hasWeakTLS && (
                  <Alert
                    type="warning"
                    showIcon
                    message={translate(
                      'ui.tlsv1_and_tlsv1_1_have_been_abandoned_by',
                    )}
                  />
                )}
                <Button
                  type="primary"
                  loading={saving}
                  disabled={tlsValue.length === 0}
                  onClick={() => void handleSaveTLS()}
                >
                  {translate('ui.save_2')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
