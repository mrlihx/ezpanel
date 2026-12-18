import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  Row,
  Col,
  Button,
  Card,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Tabs,
  Typography,
  Upload,
} from 'antd';
import { UploadOutlined } from '@ant-design/icons';
import {
  deleteSSLBinding,
  saveSSLBinding,
  sslBindingCertificate,
  type SSLBinding,
} from '../../api/website';
import CertificateWorkspace from '../../components/CertificateWorkspace';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import SiteCertificateReminder from './SiteCertificateReminder';
import type { SiteSettingsState } from './SiteSettingsContent';

type Props = Pick<
  SiteSettingsState,
  'finish' | 'id' | 'manageable' | 'pending' | 'setError' | 'setPending'
> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
};

type BindingInput = Parameters<typeof saveSSLBinding>[1];

function CertificateEditor({
  binding,
  id,
  disabled,
  pending,
  onError,
  onSave,
  onClose,
}: {
  binding?: SSLBinding;
  id: string;
  disabled: boolean;
  pending: boolean;
  onError: (error: string) => void;
  onSave: (
    data: Pick<
      BindingInput,
      'cert' | 'key' | 'forceHttps' | 'allowDomainMismatch'
    >,
  ) => void;
  onClose: () => Promise<void>;
}) {
  const [certDraft, setCert] = useState<string>();
  const [keyDraft, setKey] = useState<string>();
  const details = useQuery({
    queryKey: ['ssl-binding-certificate', id, binding?.id],
    queryFn: ({ signal }) => sslBindingCertificate(id, binding!.id, signal),
    enabled: !!binding,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const cert = certDraft ?? details.data?.certificate ?? '';
  const key = keyDraft ?? details.data?.privateKey ?? '';
  const [forceHttps, setForceHttps] = useState(binding?.forceHttps ?? false);
  const [certificateName, setCertificateName] = useState('');
  const [keyName, setKeyName] = useState('');

  async function upload(file: File, isKey: boolean) {
    if (file.size > 2 * 1024 * 1024) {
      onError(translate('ui.single_pem_file_cannot_exceed_2_mib'));
      return false;
    }
    try {
      const value = await file.text();
      if (isKey) {
        setKey(value);
        setKeyName(file.name);
      } else {
        setCert(value);
        setCertificateName(file.name);
      }
      onError('');
    } catch {
      onError(translate('ui.failed_to_read_certificate_file'));
    }
    return false;
  }

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Card size="small" style={{ width: '100%' }}>
        <Row gutter={[24, 12]}>
          <Col xs={24} md={12}>
            <Typography.Text strong>
              {translate('ui.certificate_brand')}
            </Typography.Text>
            <Typography.Text style={{ marginInlineStart: SPACING.sm }}>
              {binding
                ? details.data?.issuer ||
                  (details.isPending ? translate('ui.reading_4') : '—')
                : translate('ui.unconfigured_certificate')}
            </Typography.Text>
          </Col>
          <Col xs={24} md={12}>
            <Typography.Text strong>{translate('ui.due_date')}</Typography.Text>
            <Typography.Text style={{ marginInlineStart: SPACING.sm }}>
              {details.data?.expireAt || binding?.expireAt
                ? formatTime(details.data?.expireAt ?? binding!.expireAt)
                : '—'}
            </Typography.Text>
          </Col>
          <Col span={24}>
            <Typography.Text strong>
              {translate('ui.authenticate_domain_name')}
            </Typography.Text>
            <Typography.Text style={{ marginInlineStart: SPACING.sm }}>
              {(details.data?.domains ?? binding?.sans ?? []).join('、') || '—'}
            </Typography.Text>
          </Col>
          <Col xs={24} md={12}>
            <Space size="small">
              <Typography.Text strong>
                {translate('ui.force_https')}
              </Typography.Text>
              <Switch
                aria-label={translate('ui.force_https')}
                checked={forceHttps}
                disabled={disabled || pending}
                onChange={setForceHttps}
              />
            </Space>
          </Col>
          <Col xs={24} md={12}>
            <Space size="small" wrap>
              <Typography.Text strong>
                {translate('ui.synchronising_folder_2')}
              </Typography.Text>
              <SiteCertificateReminder
                target={binding ? `${id}/${binding.id}` : undefined}
                disabled={disabled || pending}
                onError={onError}
              />
            </Space>
          </Col>
        </Row>
      </Card>
      {details.isError && (
        <Alert
          type="error"
          showIcon
          message={details.error.message}
          action={
            <Button size="small" onClick={() => void details.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <Row gutter={[16, 16]}>
        <Col xs={24} md={12}>
          <Space direction="vertical" style={{ width: '100%' }}>
            <Typography.Text strong>
              {translate('ui.certificate_pem')}
            </Typography.Text>
            <Input.TextArea
              aria-label={translate('ui.certificate')}
              rows={8}
              value={cert}
              disabled={disabled || pending}
              onChange={(event) => setCert(event.target.value)}
              placeholder="-----BEGIN CERTIFICATE-----"
              spellCheck={false}
              style={{ fontFamily: MONO_FONT }}
            />
            <Upload
              accept=".pem,.crt,.cer"
              showUploadList={false}
              disabled={disabled || pending}
              beforeUpload={(file) => upload(file, false)}
            >
              <Button icon={<UploadOutlined />} disabled={disabled || pending}>
                {translate('ui.upload_certificate_chain')}
              </Button>
            </Upload>
            {certificateName && (
              <Typography.Text type="secondary">
                {certificateName}
              </Typography.Text>
            )}
          </Space>
        </Col>
        <Col xs={24} md={12}>
          <Space direction="vertical" style={{ width: '100%' }}>
            <Typography.Text strong>
              {translate('ui.private_key_key')}
            </Typography.Text>
            <Input.TextArea
              aria-label={translate('ui.private_key')}
              rows={8}
              value={key}
              disabled={disabled || pending}
              onChange={(event) => setKey(event.target.value)}
              placeholder="-----BEGIN PRIVATE KEY-----"
              spellCheck={false}
              autoComplete="off"
              style={{ fontFamily: MONO_FONT }}
            />
            <Upload
              accept=".pem,.key"
              showUploadList={false}
              disabled={disabled || pending}
              beforeUpload={(file) => upload(file, true)}
            >
              <Button icon={<UploadOutlined />} disabled={disabled || pending}>
                {translate('ui.uploading_private_keys')}
              </Button>
            </Upload>
            {keyName && (
              <Typography.Text type="secondary">{keyName}</Typography.Text>
            )}
          </Space>
        </Col>
      </Row>
      <Space wrap>
        <Button
          type="primary"
          disabled={disabled || !cert.trim() || !key.trim()}
          loading={pending}
          onClick={() =>
            onSave({
              cert:
                certDraft !== undefined || keyDraft !== undefined || !binding
                  ? cert
                  : undefined,
              key:
                certDraft !== undefined || keyDraft !== undefined || !binding
                  ? key
                  : undefined,
              forceHttps,
              allowDomainMismatch:
                certDraft === undefined &&
                keyDraft === undefined &&
                binding?.allowMismatch,
            })
          }
        >
          {translate('ui.save_ssl')}
        </Button>
        <Popconfirm
          title={translate('ui.close_ssl_from_the_selected_certificate')}
          description={
            binding?.coveredDomains.length
              ? translate(
                  'ui.affected_domain_name',
                  binding.coveredDomains.join('、'),
                )
              : translate('ui.after_closing_the_domain_name_that_has_lost')
          }
          onConfirm={onClose}
        >
          <Button danger disabled={!binding || disabled || pending}>
            {translate('ui.close_ssl')}
          </Button>
        </Popconfirm>
      </Space>
    </Space>
  );
}

export default function SiteSslPanel({
  finish,
  id,
  manageable,
  pending,
  setError,
  setPending,
  site,
}: Props) {
  const bindings = site.sslBindings ?? [];
  const uncovered = site.uncoveredDomains ?? [];
  const client = useQueryClient();
  const [selection, setSelection] = useState<string>();
  const [editorRevision, setEditorRevision] = useState(0);
  const domainOptions = uncovered.map((host) => ({
    value: `domain:${host}`,
    label: host,
  }));
  const bindingOptions = bindings.map((binding) => {
    const names = binding.sans.filter((host) => host.startsWith('*.'));
    const label = (
      names.length
        ? names
        : binding.coveredDomains.length
          ? binding.coveredDomains
          : binding.domains
    ).join('、');
    return {
      value: `binding:${binding.id}`,
      label:
        binding.coveredDomains.length > 1
          ? translate(
              'ui.overrided_domain_name',
              label,
              binding.coveredDomains.length,
            )
          : label || translate('ui.configured_certificates'),
    };
  });
  const options = [
    { label: translate('ui.unoverrided_domain_name'), options: domainOptions },
    { label: translate('ui.configured_certificates'), options: bindingOptions },
  ].filter((group) => group.options.length > 0);
  const firstDomain = site.domains[0]
    ?.replace(/^([^:]+):\d+$/, '$1')
    .replace(/^(\[[^\]]+\]):\d+$/, '$1');
  const firstBinding = bindings.find((binding) =>
    binding.coveredDomains.includes(firstDomain ?? ''),
  );
  const selected = options.some((group) =>
    group.options.some((option) => option.value === selection),
  )
    ? selection
    : (domainOptions[0]?.value ??
      (firstBinding ? `binding:${firstBinding.id}` : bindingOptions[0]?.value));
  const editing = bindings.find(
    (binding) => `binding:${binding.id}` === selected,
  );
  const targetDomains = editing
    ? editing.coveredDomains.length
      ? editing.coveredDomains
      : editing.domains
    : selected?.startsWith('domain:')
      ? [selected.slice('domain:'.length)]
      : [];

  async function update(action: () => Promise<unknown>) {
    setError('');
    setPending(true);
    try {
      await action();
      await finish();
    } finally {
      setPending(false);
    }
  }

  function reportError(error: unknown) {
    setError(
      error instanceof Error ? error.message : translate('ui.request_failed'),
    );
  }

  async function deploy(data: BindingInput) {
    if (!manageable || pending || !targetDomains.length) {
      throw new Error(
        translate('ui.please_select_the_domain_name_or_certificate_binding'),
      );
    }
    await update(async () => {
      const saved = await saveSSLBinding(id, {
        ...data,
        bindingId: editing?.id,
        domains: targetDomains,
      });
      const binding = saved.sslBindings?.find(
        (item) =>
          item.id === editing?.id ||
          item.coveredDomains.includes(targetDomains[0]),
      );
      if (binding && editing) {
        await client.invalidateQueries({
          queryKey: ['ssl-binding-certificate', id, binding.id],
          refetchType: 'none',
        });
        setSelection(`binding:${binding.id}`);
      } else {
        setSelection(undefined);
      }
    });
    setEditorRevision((revision) => revision + 1);
  }

  return (
    <Tabs
      items={[
        {
          key: 'current',
          label: translate('ui.domain_name_certificate_management'),
          children: (
            <Space direction="vertical" size="middle" style={{ width: '100%' }}>
              <Flex align="center" wrap gap={SPACING.sm}>
                <Typography.Text strong>
                  {translate('ui.domain_name')}
                </Typography.Text>
                <Select
                  aria-label={translate('ui.select_a_certificate')}
                  value={selected}
                  placeholder={translate('ui.please_select_a_domain_name')}
                  style={{ width: 'min(100%, 440px)' }}
                  options={options}
                  disabled={pending || !options.length}
                  onChange={(value) => {
                    setSelection(value);
                    setError('');
                  }}
                />
              </Flex>
              {targetDomains.length > 0 && (
                <CertificateEditor
                  key={`${editing?.id ?? selected}:${editorRevision}`}
                  binding={editing}
                  id={id}
                  disabled={!manageable}
                  pending={pending}
                  onError={setError}
                  onSave={(data) => void deploy(data).catch(reportError)}
                  onClose={async () => {
                    if (!editing) return;
                    try {
                      await update(() => deleteSSLBinding(id, editing.id));
                      setSelection(
                        targetDomains[0]
                          ? `domain:${targetDomains[0]}`
                          : undefined,
                      );
                    } catch (error) {
                      reportError(error);
                      throw error;
                    }
                  }}
                />
              )}
            </Space>
          ),
        },
        ...(['free', 'folder'] as const).map((mode) => ({
          key: mode,
          label:
            mode === 'free'
              ? translate('ui.free_certificate')
              : translate('ui.certificate_folder'),
          children: (
            <CertificateWorkspace
              mode={mode}
              defaultDomains={
                mode === 'free' && !editing && uncovered.length
                  ? uncovered
                  : targetDomains
              }
              siteId={id}
              onDeploy={(certificateId) =>
                deploy({
                  certificateId,
                  forceHttps: editing?.forceHttps ?? false,
                })
              }
            />
          ),
        })),
      ]}
    />
  );
}
