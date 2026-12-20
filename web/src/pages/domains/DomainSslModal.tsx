import { useMemo, useState } from 'react';
import { bi } from '../../i18n';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Modal,
  Radio,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ShieldCheck } from 'lucide-react';
import {
  certificateBrands,
  createCertificateOrder,
  type CertificateAlgorithm,
  type CertificateBrandId,
} from '../../api/certificate';
import { listDNSRecords, type HostedDomain } from '../../api/domain';
import CertificateBrandCards, {
  FALLBACK_CERTIFICATE_BRANDS,
} from '../../components/CertificateBrandCards';
import { useMessageBox } from '../../stores/messageBox';

function buildWildcardCoverage(
  rootDomain: string,
  selected: string[],
  autoWildcard: boolean,
): string[] {
  const root = rootDomain.toLowerCase();
  if (!autoWildcard) {
    return [...new Set(selected)];
  }
  const result = new Set<string>();
  for (const raw of selected) {
    const d = raw.toLowerCase().trim();
    if (!d) continue;
    if (d === root) {
      result.add(`*.${root}`);
      result.add(root);
      continue;
    }
    const dot = d.indexOf('.');
    if (dot > 0) {
      const parent = d.slice(dot + 1);
      if (parent === root || parent.endsWith(`.${root}`)) {
        result.add(`*.${parent}`);
        continue;
      }
    }
    result.add(d);
  }
  return [...result];
}

export default function DomainSslModal({
  domain,
  onClose,
}: {
  domain: HostedDomain | null;
  onClose: () => void;
}) {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [selectedDomains, setSelectedDomains] = useState<string[]>([]);
  const [selectionTouched, setSelectionTouched] = useState(false);
  const [autoWildcard, setAutoWildcard] = useState(true);
  const [brand, setBrand] = useState<CertificateBrandId>('letsencrypt');
  const [algorithm, setAlgorithm] = useState<CertificateAlgorithm>('rsa2048');

  const recordsQuery = useQuery({
    queryKey: ['domain-records', domain?.id],
    queryFn: ({ signal }) => listDNSRecords(domain!.id, signal),
    enabled: Boolean(domain),
  });

  const brandsQuery = useQuery({
    queryKey: ['certificate-brands'],
    queryFn: ({ signal }) => certificateBrands(signal),
    enabled: Boolean(domain),
  });

  const brands = useMemo(
    () => brandsQuery.data ?? FALLBACK_CERTIFICATE_BRANDS,
    [brandsQuery.data],
  );

  const candidateDomains = useMemo(() => {
    if (!domain) return [];
    const root = domain.domain.toLowerCase();
    const set = new Set<string>([root]);
    for (const r of recordsQuery.data?.records ?? []) {
      const host = (r.host ?? '').trim().toLowerCase();
      if (
        !host ||
        host === '@' ||
        host.includes('*') ||
        host.startsWith('_acme-challenge') ||
        host.startsWith('_')
      ) {
        continue;
      }
      const fqdn =
        host === root || host.endsWith(`.${root}`) ? host : `${host}.${root}`;
      set.add(fqdn);
    }
    return [...set];
  }, [domain, recordsQuery.data?.records]);

  const effectiveSelected = useMemo(() => {
    if (!domain) return [];
    if (!selectionTouched) {
      return [domain.domain.toLowerCase()];
    }
    return selectedDomains;
  }, [domain, selectionTouched, selectedDomains]);

  const coverageDomains = useMemo(() => {
    if (!domain) return [];
    return buildWildcardCoverage(
      domain.domain,
      effectiveSelected,
      autoWildcard,
    );
  }, [domain, effectiveSelected, autoWildcard]);

  const selectedBrandMeta = useMemo(
    () => brands.find((b) => b.id === brand),
    [brands, brand],
  );

  const applyMutation = useMutation({
    mutationFn: async () => {
      if (!domain) return;
      if (coverageDomains.length === 0) {
        throw new Error(
          bi('请至少勾选一个覆盖域名', 'Please select at least one domain'),
        );
      }
      if (effectiveSelected.length > 50) {
        throw new Error(
          bi(
            '每次最多选择 50 个域名',
            'You can select up to 50 domains at a time',
          ),
        );
      }
      return createCertificateOrder({
        domains: coverageDomains,
        method: 'dns-01',
        dnsProvider: `domain:${domain.id}`,
        brand,
        algorithm,
        email: '',
        acceptTerms: true,
      });
    },
    onSuccess: async (res) => {
      message.success(
        bi(
          'SSL 证书申请已提交，正在通过托管 DNS 自动验证签发',
          'SSL certificate request submitted; verifying via hosted DNS',
        ),
      );
      await queryClient.invalidateQueries({ queryKey: ['certificates'] });
      await queryClient.invalidateQueries({ queryKey: ['certificate-orders'] });
      handleClose();
      if (res?.taskId) {
        useMessageBox.getState().show(res.taskId);
      }
    },
  });

  const handleClose = () => {
    applyMutation.reset();
    setSelectionTouched(false);
    setSelectedDomains([]);
    setAutoWildcard(true);
    setBrand('letsencrypt');
    setAlgorithm('rsa2048');
    onClose();
  };

  const toggleDomain = (d: string, checked: boolean) => {
    const base = effectiveSelected;
    let next: string[];
    if (checked) {
      if (base.length >= 50) {
        message.warning(
          bi(
            '每次最多选择 50 个域名',
            'You can select up to 50 domains at a time',
          ),
        );
        return;
      }
      next = [...new Set([...base, d])];
    } else {
      next = base.filter((x) => x !== d);
    }
    setSelectionTouched(true);
    setSelectedDomains(next);
  };

  return (
    <Modal
      open={Boolean(domain)}
      width={720}
      centered
      onCancel={handleClose}
      destroyOnHidden
      title={
        <Space size={10} align="center">
          <div
            style={{
              width: 36,
              height: 36,
              borderRadius: 10,
              background: token.colorPrimaryBg,
              color: token.colorPrimary,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              flexShrink: 0,
            }}
          >
            <ShieldCheck size={19} />
          </div>
          <div>
            <Space size={8} align="center">
              <span style={{ fontWeight: 600, fontSize: 15 }}>
                {bi('一键申请 SSL 证书', 'Issue SSL Certificate')}
              </span>
              {domain && (
                <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                  {domain.domain}
                </Tag>
              )}
            </Space>
            <div>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi(
                  '选择品牌与覆盖域名，全自动 DNS 验证',
                  'Choose a CA brand and domains for automatic DNS verification',
                )}
              </Typography.Text>
            </div>
          </div>
        </Space>
      }
      footer={
        <Space>
          <Button onClick={handleClose}>{bi('取消', 'Cancel')}</Button>
          <Button
            type="primary"
            loading={applyMutation.isPending}
            disabled={
              coverageDomains.length === 0 ||
              Boolean(selectedBrandMeta && !selectedBrandMeta.configured)
            }
            onClick={() => void applyMutation.mutateAsync()}
          >
            {bi('开始自动签发', 'Issue Certificate')}
          </Button>
        </Space>
      }
    >
      <Space
        direction="vertical"
        size={16}
        style={{ width: '100%', marginTop: 8 }}
      >
        {applyMutation.error && (
          <Alert
            type="error"
            showIcon
            message={
              applyMutation.error instanceof Error
                ? applyMutation.error.message
                : bi('提交证书申请失败', 'Failed to submit certificate request')
            }
          />
        )}

        <div>
          <Typography.Text
            strong
            style={{ display: 'block', marginBottom: 8, fontSize: 13 }}
          >
            <span style={{ color: token.colorError }}>*</span>{' '}
            {bi('证书品牌', 'Certificate Brand')}
          </Typography.Text>
          <CertificateBrandCards
            value={brand}
            onChange={setBrand}
            onNavigateBrands={handleClose}
          />
        </div>

        <div>
          <Typography.Text
            strong
            style={{ display: 'block', marginBottom: 8, fontSize: 13 }}
          >
            {bi('密钥算法', 'Key Algorithm')}
          </Typography.Text>
          <Radio.Group
            value={algorithm}
            onChange={(e) => setAlgorithm(e.target.value)}
            options={[
              { value: 'rsa2048', label: 'RSA 2048' },
              { value: 'rsa4096', label: 'RSA 4096' },
              { value: 'ecdsa256', label: 'ECDSA P-256' },
              { value: 'ecdsa384', label: 'ECDSA P-384' },
            ]}
          />
        </div>

        <div>
          <Typography.Text
            strong
            style={{ display: 'block', marginBottom: 8, fontSize: 13 }}
          >
            <span style={{ color: token.colorError }}>*</span>{' '}
            {bi('覆盖域名（可多选）', 'Domains (multi-select)')}
          </Typography.Text>
          <Spin spinning={recordsQuery.isLoading}>
            <div
              style={{
                border: `1px solid ${token.colorBorderSecondary}`,
                borderRadius: 10,
                maxHeight: 200,
                overflowY: 'auto',
                padding: '10px 14px',
                background: token.colorBgContainer,
              }}
            >
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                  gap: '8px 12px',
                }}
              >
                <Checkbox
                  checked={
                    candidateDomains.length > 0 &&
                    effectiveSelected.length ===
                      Math.min(candidateDomains.length, 50)
                  }
                  indeterminate={
                    effectiveSelected.length > 0 &&
                    effectiveSelected.length <
                      Math.min(candidateDomains.length, 50)
                  }
                  onChange={(e) => {
                    setSelectionTouched(true);
                    if (e.target.checked) {
                      if (candidateDomains.length > 50) {
                        void message.warning(
                          bi(
                            '每次最多选择 50 个域名，已自动选取前 50 个',
                            'Up to 50 domains per request; selected the first 50',
                          ),
                        );
                      }
                      setSelectedDomains(candidateDomains.slice(0, 50));
                    } else {
                      setSelectedDomains([]);
                    }
                  }}
                  style={{ marginInlineStart: 0 }}
                >
                  <Typography.Text strong style={{ fontSize: 13 }}>
                    {bi('全选', 'Select All')}
                  </Typography.Text>
                </Checkbox>
                {candidateDomains.map((d) => (
                  <Checkbox
                    key={d}
                    checked={effectiveSelected.includes(d)}
                    onChange={(e) => toggleDomain(d, e.target.checked)}
                    style={{ marginInlineStart: 0, overflow: 'hidden' }}
                  >
                    <Typography.Text
                      ellipsis={{ tooltip: d }}
                      style={{ fontSize: 13, maxWidth: '100%' }}
                    >
                      {d}
                    </Typography.Text>
                  </Checkbox>
                ))}
              </div>
            </div>
          </Spin>
          <Typography.Text
            type="secondary"
            style={{ fontSize: 12, display: 'block', marginTop: 6 }}
          >
            {bi(
              '从当前域名的解析记录中选择；每次最多 50 个',
              'Select from DNS records of this domain (up to 50 per request)',
            )}
          </Typography.Text>
        </div>

        <div>
          <Typography.Text
            strong
            style={{ display: 'block', marginBottom: 8, fontSize: 13 }}
          >
            {bi('证书类型', 'Certificate Type')}
          </Typography.Text>
          <Space align="center" size={8}>
            <Switch checked={autoWildcard} onChange={setAutoWildcard} />
            <span>{bi('自动组合泛域名', 'Auto Wildcard')}</span>
          </Space>
          <Typography.Text
            type="secondary"
            style={{ fontSize: 12, display: 'block', marginTop: 6 }}
          >
            {bi(
              '子域名替换为同级泛域名，例如 xxx.xx.example.com → *.xx.example.com；根域名保留自身并组合泛域名',
              'Subdomains are replaced with sibling wildcards (e.g. a.b.example.com → *.b.example.com); root domain includes both root and wildcard',
            )}
          </Typography.Text>
          <div style={{ marginTop: 6, fontSize: 12 }}>
            <Typography.Text type="secondary">
              {bi('覆盖范围：', 'Coverage: ')}
            </Typography.Text>
            <Typography.Text strong style={{ fontSize: 12 }}>
              {coverageDomains.length > 0
                ? coverageDomains.join(' , ')
                : bi('未选择', 'None selected')}
            </Typography.Text>
          </div>
        </div>
      </Space>
    </Modal>
  );
}
