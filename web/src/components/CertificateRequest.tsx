import { bi, t as translate } from '../i18n';
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Descriptions,
  Flex,
  Form,
  Modal,
  Popconfirm,
  Select,
  Radio,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ContentSizedTable from './ContentSizedTable';
import {
  cancelCertificateOrder,
  certificateOrder,
  certificateOrders,
  completeCertificateOrder,
  createCertificateOrder,
  retryCertificateOrderDeploy,
  type Certificate,
  type CertificateAlgorithm,
  type CertificateBrandId,
  type CertificateOrder,
} from '../api/certificate';
import { listHostedDomains, type HostedDomain } from '../api/domain';
import { websites, type Website } from '../api/website';
import { usePluginList } from '../api/plugin';
import { LAYOUT, SPACING } from '../styles/tokens';
import { formatTime } from '../utils/format';
import CertificateBrandCards from './CertificateBrandCards';
import TaskDrawer from './TaskDrawer';

const orderStates = {
  creating: {
    label: translate('ui.prepare_for_validation'),
    color: 'processing',
  },
  pending: {
    label: translate('ui.waiting_for_authentication'),
    color: 'warning',
  },
  issuing: { label: translate('ui.issued_2'), color: 'processing' },
  valid: { label: translate('ui.issued'), color: 'success' },
  failed: { label: translate('ui.failed'), color: 'error' },
  cancelled: { label: translate('ui.canceled'), color: 'default' },
};
type Values = {
  brand: CertificateBrandId;
  domains: string[];
  algorithm: CertificateAlgorithm;
  method: 'http-01' | 'dns-01';
  autoWildcard?: boolean;
  dnsProvider?: string;
  siteId?: string;
  acceptTerms: boolean;
};
const inheritDNSProvider = '__inherit__';

const brandLabels: Record<CertificateBrandId, string> = {
  letsencrypt: "Let's Encrypt",
  zerossl: 'ZeroSSL',
  litessl: 'LiteSSL',
  google: 'Google Trust Services',
};

const brandTermsUrls: Record<CertificateBrandId, string> = {
  letsencrypt: 'https://letsencrypt.org/repository/',
  zerossl: 'https://zerossl.com/terms/',
  litessl: 'https://litessl.com/',
  google: 'https://pki.goog/repository/',
};

const MULTI_PART_SUFFIXES = new Set([
  'com.cn',
  'net.cn',
  'org.cn',
  'gov.cn',
  'edu.cn',
  'ac.cn',
  'co.uk',
  'org.uk',
  'gov.uk',
  'ac.uk',
  'com.hk',
  'org.hk',
  'com.tw',
  'org.tw',
  'co.jp',
  'ne.jp',
  'or.jp',
  'com.au',
  'net.au',
  'org.au',
  'com.sg',
  'com.my',
  'co.kr',
]);

function combineWildcardDomains(
  selected: string[],
  knownRoot?: string,
): string[] {
  const normalizedRoot = knownRoot?.trim().toLowerCase() ?? '';
  const result = new Set<string>();
  for (const raw of selected) {
    const d = raw.replace(/:\d+$/, '').trim().toLowerCase();
    if (!d) continue;
    if (d.startsWith('*.')) {
      result.add(d);
      continue;
    }
    if (normalizedRoot && d === normalizedRoot) {
      result.add(`*.${d}`);
      result.add(d);
      continue;
    }
    const parts = d.split('.').filter(Boolean);
    const isApexMultiSuffix =
      parts.length === 3 && MULTI_PART_SUFFIXES.has(`${parts[1]}.${parts[2]}`);
    if (parts.length === 2 || isApexMultiSuffix) {
      result.add(`*.${d}`);
      result.add(d);
    } else if (parts.length >= 3) {
      const parent = parts.slice(1).join('.');
      result.add(`*.${parent}`);
    } else {
      result.add(d);
    }
  }
  return [...result];
}

function findMatchedHostedDomain(
  domainList: string[],
  hosted: HostedDomain[],
): HostedDomain | undefined {
  const normalized = domainList
    .map((raw) =>
      raw.replace(/:\d+$/, '').replace(/^\*\./, '').trim().toLowerCase(),
    )
    .filter(Boolean);
  if (normalized.length === 0 || hosted.length === 0) return undefined;
  const sorted = [...hosted].sort((a, b) => b.domain.length - a.domain.length);
  let common: HostedDomain | undefined;
  for (const clean of normalized) {
    const hit = sorted.find(
      (h) => clean === h.domain || clean.endsWith(`.${h.domain}`),
    );
    if (!hit) return undefined;
    if (!common) {
      common = hit;
    } else if (common.id !== hit.id) {
      return undefined;
    }
  }
  return common;
}

export default function CertificateRequest({
  defaultDomains,
  siteId,
  autoTempSite,
  renewal,
  onDeploy,
}: {
  defaultDomains?: string[];
  siteId?: string;
  autoTempSite?: boolean;
  renewal?: Certificate;
  onDeploy?: (id: string) => Promise<void | false>;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<Values>();
  const importing = renewal?.source === 'import';
  const defaultMethod =
    renewal?.validationMethod || (importing ? 'dns-01' : 'http-01');
  const brand =
    Form.useWatch('brand', form) ?? ('letsencrypt' as CertificateBrandId);
  const activeBrand = renewal?.brand ?? brand;
  const activeBrandName = brandLabels[activeBrand] ?? "Let's Encrypt";
  const activeBrandTermsUrl =
    brandTermsUrls[activeBrand] ?? brandTermsUrls.letsencrypt;
  const method = Form.useWatch('method', form) ?? defaultMethod;
  const autoWildcard = Form.useWatch('autoWildcard', form) ?? true;
  const watchedDomains = Form.useWatch('domains', form);
  const domains = useMemo(() => watchedDomains ?? [], [watchedDomains]);
  const [requestOpen, setRequestOpen] = useState(false);
  const domainOptions = useMemo(
    () => [
      ...new Set(
        (renewal?.domains ?? defaultDomains ?? [])
          .map((domain) => domain.replace(/:\d+$/, '').trim().toLowerCase())
          .filter(Boolean),
      ),
    ],
    [renewal?.domains, defaultDomains],
  );
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [taskId, setTaskId] = useState<string | null>(null);
  const [taskOpen, setTaskOpen] = useState(false);
  const [orderId, setOrderId] = useState<string>();
  const methodTouchedRef = useRef(false);
  const autoMatchedDNSRef = useRef(false);
  const orders = useQuery({
    queryKey: ['certificate-orders', siteId],
    queryFn: () => certificateOrders(siteId),
    enabled: !renewal,
  });
  const plugins = usePluginList();
  const hostedDomainsQuery = useQuery({
    queryKey: ['hosted-domains'],
    queryFn: ({ signal }) => listHostedDomains(undefined, signal),
  });
  const hostedDomains = useMemo(
    () => hostedDomainsQuery.data ?? [],
    [hostedDomainsQuery.data],
  );
  const hostedDNSOptions = hostedDomains.map((h) => ({
    value: `domain:${h.id}`,
    label: bi(
      `${h.domain}（托管 DNS · ${h.providerName}）`,
      `${h.domain} (Hosted DNS · ${h.providerName})`,
    ),
  }));
  const pluginDNSOptions = (plugins.data ?? []).flatMap((plugin) =>
    plugin.runtimeStatus === 'running' && plugin.dnsProvider
      ? [{ value: plugin.id, label: plugin.dnsProvider.title }]
      : [],
  );
  const dnsProviders = [...hostedDNSOptions, ...pluginDNSOptions];

  useEffect(() => {
    if (renewal || methodTouchedRef.current || hostedDomains.length === 0) {
      return;
    }
    const candidates =
      domains.length > 0
        ? domains
        : domainOptions.length > 0
          ? domainOptions
          : [];
    const matched = findMatchedHostedDomain(candidates, hostedDomains);
    if (matched) {
      autoMatchedDNSRef.current = true;
      form.setFieldsValue({
        method: 'dns-01',
        dnsProvider: `domain:${matched.id}`,
      });
    } else if (autoMatchedDNSRef.current) {
      autoMatchedDNSRef.current = false;
      form.setFieldsValue({
        dnsProvider: '',
      });
    }
  }, [renewal, domains, domainOptions, hostedDomains, form]);
  const detail = useQuery({
    queryKey: ['certificate-order', orderId],
    queryFn: () => certificateOrder(orderId!),
    enabled: !!orderId,
  });
  const sites = useQuery({
    queryKey: ['certificate-http-sites'],
    queryFn: async () => {
      const list: Website[] = [];
      let page = 1;
      for (;;) {
        const result = await websites(page++, 100, '');
        list.push(...result.list);
        if ((page - 1) * 100 >= result.total) return list;
      }
    },
    enabled: !siteId && !autoTempSite && method === 'http-01',
  });
  const requestedDomains = domains
    .map((value: string) => value.trim().toLowerCase())
    .filter(Boolean);
  const eligibleSites = sites.data?.filter(
    (site) =>
      site.enabled &&
      requestedDomains.every((domain: string) =>
        site.domains.some(
          (binding) => binding === domain || binding === `${domain}:80`,
        ),
      ),
  );
  const pendingDeployRef = useRef<{ taskId: string; orderId: string } | null>(
    null,
  );
  const refresh = async () => {
    await Promise.all([
      ...(renewal ? [] : [orders.refetch()]),
      client.invalidateQueries({ queryKey: ['certificates'] }),
      ...(orderId ? [detail.refetch()] : []),
    ]);
  };
  const run = async (key: string, action: () => Promise<void>) => {
    setBusy(key);
    setError('');
    try {
      await action();
    } catch (e) {
      setError(
        e instanceof Error ? e.message : translate('ui.operation_failed'),
      );
    } finally {
      setBusy('');
    }
  };
  const showTask = (id: string) => {
    setTaskId(id);
    setTaskOpen(true);
  };
  const submit = (values: Values) => {
    if (busy) return;
    const rawDomains = values.domains
      .map((value) => value.trim())
      .filter(Boolean);
    const matchedHosted = findMatchedHostedDomain(rawDomains, hostedDomains);
    const submitDomains =
      !renewal && values.method === 'dns-01' && values.autoWildcard !== false
        ? combineWildcardDomains(rawDomains, matchedHosted?.domain)
        : rawDomains;
    return run('submit', async () => {
      const result = await createCertificateOrder({
        domains: submitDomains,
        brand: renewal ? undefined : (values.brand ?? 'letsencrypt'),
        algorithm: values.algorithm,
        email: '',
        method: values.method,
        dnsProvider:
          values.method === 'dns-01' &&
          values.dnsProvider !== inheritDNSProvider
            ? values.dnsProvider || undefined
            : undefined,
        inheritDNSProvider:
          values.method === 'dns-01' &&
          values.dnsProvider === inheritDNSProvider,
        siteId:
          siteId ||
          (!autoTempSite && values.method === 'http-01' ? values.siteId : ''),
        renewalId: renewal?.id,
        acceptTerms: true,
      });
      form.setFieldValue('acceptTerms', false);
      setRequestOpen(false);
      setOrderId(result.orderId);
      if (onDeploy) {
        pendingDeployRef.current = {
          taskId: result.taskId,
          orderId: result.orderId,
        };
      }
      showTask(result.taskId);
      if (!renewal) {
        await orders.refetch();
      }
    });
  };
  const deployOrder = (order: CertificateOrder) =>
    run(`deploy-${order.id}`, async () => {
      if (order.autoDeploy && order.status === 'failed') {
        const result = await retryCertificateOrderDeploy(order.id);
        showTask(result.taskId);
        await refresh();
        return;
      }
      if (!onDeploy || (await onDeploy(order.certificateId)) === false) return;
      void message.success(translate('ui.certificate_deployed'));
    });
  const activeOrder = detail.data;
  const requestForm = (
    <Form
      form={form}
      layout="horizontal"
      labelCol={{ sm: { span: 5 } }}
      wrapperCol={{ sm: { span: 19 } }}
      labelWrap
      colon={false}
      labelAlign="left"
      initialValues={{
        brand: renewal?.brand ?? ('letsencrypt' as CertificateBrandId),
        domains: [
          ...new Set(
            (renewal?.domains ?? defaultDomains ?? [])
              .map((domain) => domain.replace(/:\d+$/, '').trim().toLowerCase())
              .filter(Boolean),
          ),
        ],
        algorithm: renewal?.algorithm ?? 'rsa2048',
        method: defaultMethod,
        autoWildcard: true,
        dnsProvider: renewal && !importing ? inheritDNSProvider : '',
        acceptTerms: false,
      }}
      onFinish={(values) => void submit(values)}
    >
      <Form.Item label={translate('ui.certificate_brand')} name="brand">
        <CertificateBrandCards disabled={!!renewal} />
      </Form.Item>
      <Form.Item label={translate('ui.certificate_algorithm')} name="algorithm">
        <Radio.Group
          disabled={!!renewal}
          options={[
            { value: 'rsa2048', label: 'RSA 2048' },
            { value: 'rsa4096', label: 'RSA 4096' },
            { value: 'ecdsa256', label: 'ECDSA P-256' },
            { value: 'ecdsa384', label: 'ECDSA P-384' },
          ]}
        />
      </Form.Item>
      <Form.Item label={translate('ui.authentication_method')} name="method">
        <Radio.Group
          onChange={() => {
            methodTouchedRef.current = true;
          }}
          options={[
            { value: 'http-01', label: translate('ui.http_file_validation') },
            { value: 'dns-01', label: translate('ui.dns_authentication') },
          ]}
        />
      </Form.Item>
      {method === 'dns-01' && (
        <Form.Item label={translate('ui.dns_channel')} name="dnsProvider">
          <Select
            options={
              renewal && !importing
                ? [
                    {
                      value: inheritDNSProvider,
                      label: translate(
                        'ui.continue_the_original_authentication_channel',
                      ),
                    },
                    { value: '', label: translate('ui.manual_dns') },
                    ...dnsProviders,
                  ]
                : [
                    { value: '', label: translate('ui.manual_dns') },
                    ...dnsProviders,
                  ]
            }
          />
        </Form.Item>
      )}
      <Form.Item label={translate('ui.application_for_domain_name')} required>
        {domainOptions.length > 0 && (
          <Checkbox
            checked={domains.length === domainOptions.length}
            indeterminate={
              domains.length > 0 && domains.length < domainOptions.length
            }
            onChange={(event) =>
              form.setFieldValue(
                'domains',
                event.target.checked ? domainOptions : [],
              )
            }
            style={{ marginBottom: SPACING.sm }}
          >
            {translate('ui.select_all')}
          </Checkbox>
        )}
        <Form.Item
          name="domains"
          noStyle
          rules={[
            {
              required: true,
              type: 'array',
              min: 1,
              message: translate('ui.please_select_an_application_domain_name'),
            },
          ]}
        >
          {domainOptions.length > 0 ? (
            <Checkbox.Group
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: SPACING.sm,
              }}
              options={domainOptions}
            />
          ) : (
            <Select
              mode="tags"
              tokenSeparators={[',', ' ', '\n']}
              placeholder={translate('ui.press_back_when_entering_domain_name')}
            />
          )}
        </Form.Item>
      </Form.Item>
      {!renewal && method === 'dns-01' && (
        <Form.Item
          label={bi('自动组合泛域名', 'Auto Wildcard')}
          extra={
            domains.length > 0 ? (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi('覆盖范围：', 'Coverage: ')}
                {(autoWildcard
                  ? combineWildcardDomains(
                      domains,
                      findMatchedHostedDomain(domains, hostedDomains)?.domain,
                    )
                  : domains
                ).join(' , ')}
              </Typography.Text>
            ) : undefined
          }
        >
          <Form.Item name="autoWildcard" valuePropName="checked" noStyle>
            <Switch />
          </Form.Item>
        </Form.Item>
      )}
      {!siteId && !autoTempSite && method === 'http-01' && (
        <Form.Item
          label={translate('ui.validation_of_website')}
          name="siteId"
          rules={[
            {
              required: true,
              message: translate('ui.select_the_80_port_site_to_bind_these'),
            },
            {
              validator: (_, value) =>
                !value || eligibleSites?.some((site) => site.id === value)
                  ? Promise.resolve()
                  : Promise.reject(
                      new Error(
                        translate(
                          'ui.the_selected_site_is_disabled_or_some_domains',
                        ),
                      ),
                    ),
            },
          ]}
          extra={translate('ui.displays_only_those_sites_that_are_enabled_and')}
        >
          <Select
            showSearch
            optionFilterProp="label"
            loading={sites.isFetching}
            placeholder={translate('ui.select_a_site_to_verify')}
            options={eligibleSites?.map((site) => ({
              value: site.id,
              label: `${site.name} · ${site.domains.join(bi('、', ', '))}`,
            }))}
          />
        </Form.Item>
      )}
      {sites.isError && !siteId && !autoTempSite && method === 'http-01' && (
        <Alert
          type="error"
          message={sites.error.message}
          action={
            <Button onClick={() => void sites.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <Form.Item
        name="acceptTerms"
        label={renewal ? ' ' : undefined}
        wrapperCol={renewal ? undefined : { sm: { offset: 5, span: 19 } }}
        valuePropName="checked"
        rules={[
          {
            validator: (_, value) =>
              value
                ? Promise.resolve()
                : Promise.reject(
                    new Error(
                      translate('ui.accept_the_terms_of_service_to_continue'),
                    ),
                  ),
          },
        ]}
      >
        <Checkbox>
          {translate('ui.agreed')}{' '}
          <Typography.Link
            href={activeBrandTermsUrl}
            target="_blank"
            rel="noopener noreferrer"
          >
            {bi(
              `${activeBrandName} 服务条款`,
              `${activeBrandName} Terms of Service`,
            )}
          </Typography.Link>
        </Checkbox>
      </Form.Item>
      {renewal && (
        <Flex justify="flex-end">
          <Button
            type="primary"
            htmlType="submit"
            loading={busy === 'submit'}
            disabled={!!busy}
          >
            {translate('ui.request_for_renewal')}
          </Button>
        </Flex>
      )}
    </Form>
  );
  return (
    <Flex vertical gap={SPACING.lg}>
      {error && !requestOpen && !orderId && (
        <Alert
          type="error"
          showIcon
          message={error}
          closable
          onClose={() => setError('')}
        />
      )}
      {renewal ? (
        <Flex vertical gap={SPACING.lg}>
          <Alert
            type="info"
            showIcon
            message={bi(
              `${activeBrandName} 免费证书`,
              `${activeBrandName} Free Certificate`,
            )}
            description={translate(
              'ui.http_authentication_requires_domain_name_pointing_to_the',
            )}
          />
          {requestForm}
        </Flex>
      ) : (
        <Modal
          title={translate('ui.applying_for_a_free_certificate')}
          open={requestOpen}
          destroyOnHidden
          width={LAYOUT.databaseModalWidth}
          okText={translate('ui.request_certificate')}
          confirmLoading={busy === 'submit'}
          okButtonProps={{ disabled: !!busy }}
          onOk={() => form.submit()}
          onCancel={() => {
            if (!busy) {
              setRequestOpen(false);
              setError('');
            }
          }}
        >
          <Flex vertical gap={SPACING.lg}>
            <Alert
              type="info"
              showIcon
              message={bi(
                `${activeBrandName} 免费证书`,
                `${activeBrandName} Free Certificate`,
              )}
              description={translate(
                'ui.http_authentication_requires_domain_name_pointing_to_the',
              )}
            />
            {error && (
              <Alert
                type="error"
                showIcon
                message={error}
                closable
                onClose={() => setError('')}
              />
            )}
            {requestForm}
          </Flex>
        </Modal>
      )}
      {!renewal && (
        <>
          <Flex justify="space-between" align="center">
            <Typography.Text strong>
              {translate('ui.record_of_applications')}
            </Typography.Text>
            <Space>
              <Button
                type="primary"
                onClick={() => {
                  setError('');
                  form.resetFields();
                  setRequestOpen(true);
                }}
              >
                {translate('ui.request_certificate')}
              </Button>
              <Button
                loading={orders.isFetching}
                onClick={() => void orders.refetch()}
              >
                {translate('ui.refresh_2')}
              </Button>
            </Space>
          </Flex>
          {orders.isError && (
            <Alert type="error" message={orders.error.message} />
          )}
          <ContentSizedTable<CertificateOrder>
            fillColumn="domains"
            size="small"
            rowKey="id"
            loading={orders.isPending}
            dataSource={orders.data?.list ?? []}
            pagination={{ pageSize: 5, hideOnSinglePage: true }}
            columns={[
              {
                title: translate('ui.domain_name'),
                dataIndex: 'domains',
                render: (items: string[]) => items.join(bi('、', ', ')),
              },
              {
                title: translate('ui.certificate_brand'),
                dataIndex: 'brand',
                render: (value?: CertificateBrandId) =>
                  brandLabels[value ?? 'letsencrypt'] ??
                  value ??
                  "Let's Encrypt",
              },
              {
                title: translate('ui.authentication_method'),
                dataIndex: 'method',
                render: (value: string, row: CertificateOrder) =>
                  value === 'dns-01'
                    ? row.dnsProvider
                      ? bi('自动', 'Auto')
                      : translate('ui.manual_dns')
                    : bi('HTTP 验证', 'HTTP Verification'),
              },
              {
                title: translate('ui.status_3'),
                dataIndex: 'status',
                render: (value: CertificateOrder['status'], row) => (
                  <Tag color={orderStates[value].color}>
                    {value === 'failed' && row.certificateId
                      ? translate('ui.deployment_failed')
                      : orderStates[value].label}
                  </Tag>
                ),
              },
              {
                title: translate('ui.timing_of_application'),
                dataIndex: 'createdAt',
                render: formatTime,
              },
              {
                title: translate('ui.actions_2'),
                render: (_, row) => (
                  <Space>
                    <Button
                      type="link"
                      size="small"
                      onClick={() => setOrderId(row.id)}
                    >
                      {row.status === 'pending'
                        ? translate('ui.configure_dns')
                        : translate('ui.details_2')}
                    </Button>
                    {row.certificateId &&
                      ((onDeploy &&
                        (row.status === 'valid' || row.status === 'failed')) ||
                        (row.autoDeploy && row.status === 'failed')) && (
                        <Button
                          type="link"
                          size="small"
                          disabled={!!busy}
                          loading={busy === `deploy-${row.id}`}
                          onClick={() => void deployOrder(row)}
                        >
                          {row.status === 'failed'
                            ? translate('ui.retry_deployment')
                            : translate('ui.deployment')}
                        </Button>
                      )}
                  </Space>
                ),
              },
            ]}
          />
        </>
      )}
      <Modal
        open={!!orderId}
        title={translate('ui.details_of_certificate_application')}
        loading={detail.isPending && !!orderId}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setOrderId(undefined)}
        footer={
          <Button
            loading={detail.isFetching}
            onClick={() => void detail.refetch()}
          >
            {translate('ui.refresh_status')}
          </Button>
        }
      >
        {error && (
          <Alert
            type="error"
            message={error}
            style={{ marginBottom: SPACING.lg }}
          />
        )}
        {detail.isError && (
          <Alert type="error" message={detail.error.message} />
        )}
        {activeOrder && (
          <Flex vertical gap={SPACING.lg}>
            <Descriptions
              column={1}
              size="small"
              items={[
                {
                  key: 'brand',
                  label: translate('ui.certificate_brand'),
                  children:
                    brandLabels[activeOrder.brand ?? 'letsencrypt'] ??
                    activeOrder.brand ??
                    "Let's Encrypt",
                },
                {
                  key: 'domains',
                  label: translate('ui.domain_name'),
                  children: activeOrder.domains.join(bi('、', ', ')),
                },
                {
                  key: 'algorithm',
                  label: translate('ui.certificate_algorithm'),
                  children: activeOrder.algorithm,
                },
                {
                  key: 'deploy',
                  label: translate('ui.deployment_pattern'),
                  children: activeOrder.autoDeploy
                    ? translate('ui.auto_deployment_upon_issuance')
                    : translate('ui.manual_deployment'),
                },
                {
                  key: 'status',
                  label: translate('ui.status_3'),
                  children: (
                    <Tag color={orderStates[activeOrder.status].color}>
                      {activeOrder.status === 'failed' &&
                      activeOrder.certificateId
                        ? translate('ui.deployment_failed')
                        : orderStates[activeOrder.status].label}
                    </Tag>
                  ),
                },
              ]}
            />
            {activeOrder.error && (
              <Alert type="error" message={activeOrder.error} />
            )}
            {!!activeOrder.dnsCleanupRecords?.length && (
              <Alert
                type="warning"
                showIcon
                message={bi(
                  '部分 DNS 验证记录尚未确认清理，请在 DNS 服务商中核对这些 TXT 记录。',
                  'Some DNS challenge records still need cleanup verification. Check these TXT records at your DNS provider.',
                )}
                description={activeOrder.dnsCleanupRecords.map((record) => (
                  <div key={`${record.name}:${record.value}`}>
                    <Typography.Text copyable>{record.name}</Typography.Text>
                    {' · '}
                    <Typography.Text copyable>{record.value}</Typography.Text>
                  </div>
                ))}
              />
            )}
            {activeOrder.status === 'pending' &&
              activeOrder.method === 'dns-01' && (
                <>
                  <Alert
                    type="warning"
                    showIcon
                    message={translate(
                      'ui.please_add_the_following_txt_records_to_the',
                    )}
                    description={translate(
                      'ui.there_may_be_multiple_values_for_the_same',
                    )}
                  />
                  {activeOrder.challenges.map((challenge, index) => (
                    <Descriptions
                      key={`${challenge.domain}-${index}`}
                      column={1}
                      size="small"
                      bordered
                      items={[
                        {
                          key: 'domain',
                          label: translate('ui.domain_name'),
                          children: challenge.domain,
                        },
                        {
                          key: 'type',
                          label: translate('ui.type'),
                          children: 'TXT',
                        },
                        {
                          key: 'name',
                          label: translate('ui.record_name'),
                          children: (
                            <Typography.Text
                              copyable
                              style={{ overflowWrap: 'anywhere' }}
                            >
                              {challenge.recordName}
                            </Typography.Text>
                          ),
                        },
                        {
                          key: 'value',
                          label: translate('ui.record_value'),
                          children: (
                            <Typography.Text
                              copyable
                              style={{ overflowWrap: 'anywhere' }}
                            >
                              {challenge.value}
                            </Typography.Text>
                          ),
                        },
                      ]}
                    />
                  ))}
                  <Button
                    type="primary"
                    loading={busy === 'complete'}
                    disabled={!!busy}
                    onClick={() =>
                      void run('complete', async () => {
                        const result = await completeCertificateOrder(
                          activeOrder.id,
                        );
                        if (onDeploy) {
                          pendingDeployRef.current = {
                            taskId: result.taskId,
                            orderId: activeOrder.id,
                          };
                        }
                        showTask(result.taskId);
                        await refresh();
                      })
                    }
                  >
                    {translate('ui.added_txt_continue_validation')}
                  </Button>
                  <Popconfirm
                    title={translate(
                      'ui.cancel_this_application_pending_certification',
                    )}
                    description={translate(
                      'ui.the_panel_will_keep_the_cancellation_record_and',
                    )}
                    onConfirm={() =>
                      run('cancel', async () => {
                        await cancelCertificateOrder(activeOrder.id);
                        await refresh();
                      })
                    }
                  >
                    <Button
                      danger
                      loading={busy === 'cancel'}
                      disabled={!!busy}
                    >
                      {translate('ui.cancel_applications')}
                    </Button>
                  </Popconfirm>
                </>
              )}
            {activeOrder.status === 'valid' && (
              <Alert
                type="success"
                showIcon
                message={
                  activeOrder.autoDeploy
                    ? translate(
                        'ui.certificate_issued_and_automatically_deployed',
                      )
                    : translate(
                        'ui.certificate_saved_to_local_certificate_folder',
                      )
                }
                action={
                  onDeploy &&
                  activeOrder.certificateId && (
                    <Button
                      disabled={!!busy}
                      loading={busy === `deploy-${activeOrder.id}`}
                      onClick={() => void deployOrder(activeOrder)}
                    >
                      {translate('ui.deploy_certificate')}
                    </Button>
                  )
                }
              />
            )}
            {(onDeploy || activeOrder.autoDeploy) &&
              activeOrder.status === 'failed' &&
              activeOrder.certificateId && (
                <Button
                  type="primary"
                  disabled={!!busy}
                  loading={busy === `deploy-${activeOrder.id}`}
                  onClick={() => void deployOrder(activeOrder)}
                >
                  {translate('ui.retry_deployment')}
                </Button>
              )}
            {activeOrder.taskId && (
              <Button onClick={() => showTask(activeOrder.taskId)}>
                {translate('ui.view_task_log')}
              </Button>
            )}
          </Flex>
        )}
      </Modal>
      <TaskDrawer
        taskId={taskId}
        title={translate('ui.request_certificate')}
        open={taskOpen}
        watchWhenClosed={!!onDeploy}
        onClose={() => {
          setTaskOpen(false);
          void refresh();
        }}
        onSuccess={() => {
          const pending = pendingDeployRef.current;
          if (!onDeploy || !pending || pending.taskId !== taskId) return;
          pendingDeployRef.current = null;
          void certificateOrder(pending.orderId)
            .then((order) => {
              if (
                order.status === 'valid' &&
                order.certificateId &&
                !order.autoDeploy
              ) {
                return deployOrder(order);
              }
            })
            .catch(() => {
              // 忽略拉取失败，用户可在订单详情页手动部署
            });
        }}
        onSettled={() => void refresh()}
      />
    </Flex>
  );
}
