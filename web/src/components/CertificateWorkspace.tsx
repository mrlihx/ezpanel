import { t as translate } from '../i18n';
import { useState, type Key } from 'react';
import type { TableColumnsType } from 'antd';
import ResourceActions, {
  useResourceActions,
} from '../plugins/ResourceActions';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Descriptions,
  Flex,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import { UploadOutlined } from '@ant-design/icons';
import copy from 'copy-to-clipboard';
import { useIsAdmin } from '../stores/auth';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../utils/removeCachedRows';
import ContentSizedTable from './ContentSizedTable';
import {
  certificate,
  certificates,
  deleteCertificate,
  downloadCertificate,
  importCertificate,
  type Certificate,
  type CertificateBrandId,
} from '../api/certificate';
import { LAYOUT, MONO_FONT, SPACING } from '../styles/tokens';
import { formatTime } from '../utils/format';
import CertificateRequest from './CertificateRequest';

const brandLabels: Record<CertificateBrandId, string> = {
  letsencrypt: "Let's Encrypt",
  zerossl: 'ZeroSSL',
  litessl: 'LiteSSL',
  google: 'Google Trust Services',
};

type Props = {
  mode: 'free' | 'folder';
  defaultDomains?: string[];
  siteId?: string;
  autoTempSite?: boolean;
  onDeploy?: (id: string) => Promise<void | false>;
  manage?: { onReminder?: (ids: string[]) => void };
};
export default function CertificateWorkspace(props: Props) {
  if (props.mode === 'free') return <CertificateRequest {...props} />;
  return <CertificateFolder {...props} />;
}
function CertificateFolder({
  onDeploy,
  defaultDomains,
  siteId,
  manage,
}: Props) {
  const isAdmin = useIsAdmin();
  const pluginActions = useResourceActions('certificates');
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [selection, setSelection] = useState<Key[]>([]);
  const [action, setAction] = useState<'alert' | 'delete'>(
    manage?.onReminder ? 'alert' : 'delete',
  );
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const [keyword, setKeyword] = useState('');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [viewId, setViewId] = useState<string>();
  const [importing, setImporting] = useState(false);
  const [renewal, setRenewal] = useState<Certificate>();
  const [form] = Form.useForm<{ certificate: string; privateKey: string }>();
  const list = useQuery({
    queryKey: ['certificates', page, size, keyword, !!manage],
    queryFn: () => certificates(page, size, keyword, !!manage),
  });
  const detail = useQuery({
    queryKey: ['certificate', viewId],
    queryFn: () => certificate(viewId!),
    enabled: !!viewId,
  });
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
  const upload = async (file: File, field: 'certificate' | 'privateKey') => {
    if (file.size > 2 * 1024 * 1024) {
      void message.error(translate('ui.single_pem_file_cannot_exceed_2mib'));
      return false;
    }
    form.setFieldValue(field, await file.text());
    return false;
  };
  const remove = async (ids: string[]) => {
    const removed = new Set<string>();
    const failures: string[] = [];
    for (const id of ids) {
      try {
        await deleteCertificate(id);
        removed.add(id);
      } catch (e) {
        failures.push(
          e instanceof Error ? e.message : translate('ui.could_not_delete'),
        );
      }
    }
    if (removed.size) {
      await removeCachedRows<Certificate>(client, ['certificates'], (item) =>
        removed.has(item.id),
      );
      setSelection((keys) => keys.filter((key) => !removed.has(String(key))));
      void message.success(translate('ui.certificate_deleted'));
    }
    if (failures.length) {
      setError([...new Set(failures)].join(' · '));
    }
  };
  const statusLabel = {
    creating: 'ui.prepare_for_validation',
    pending: 'ui.waiting_for_authentication',
    issuing: 'ui.issued_2',
    valid: 'ui.issued',
    failed: 'ui.failed',
    cancelled: 'ui.canceled',
  } as const;
  const managementColumns: TableColumnsType<Certificate> = [
    {
      title: translate('ui.certificate_deployed_sites'),
      dataIndex: 'deployedSites',
      render: (sites?: string[]) => sites?.join('、') || '—',
    },
    {
      title: translate('ui.authentication_method'),
      dataIndex: 'validationMethod',
      render: (method: Certificate['validationMethod']) =>
        method
          ? translate(method === 'dns-01' ? 'ui.manual_dns' : 'ui.http_file')
          : '—',
    },
    {
      title: translate('ui.certificate_order_status'),
      dataIndex: 'orderStatus',
      render: (status: Certificate['orderStatus']) =>
        status ? <Tag>{translate(statusLabel[status])}</Tag> : '—',
    },
  ];
  const pageKeys = (list.data?.list ?? []).map(({ id }) => id);
  const selectedOnPage = pageKeys.filter((id) => selection.includes(id)).length;
  const batchAction =
    action === 'alert' && manage?.onReminder ? 'alert' : 'delete';
  const runBatch = () => {
    const ids = selection.map(String);
    if (batchAction === 'alert') {
      manage?.onReminder?.(ids);
      return;
    }
    modal.confirm({
      title: translate('ui.batch_delete'),
      content: translate('ui.certificate_batch_delete_confirm', ids.length),
      okButtonProps: { danger: true },
      onOk: () => remove(ids),
    });
  };
  return (
    <Flex vertical gap={SPACING.lg}>
      <Flex gap={SPACING.sm} wrap justify="space-between">
        <Input.Search
          aria-label={translate(
            'ui.search_for_certificate_domain_name_or_issuing_agency',
          )}
          placeholder={translate('ui.search_for_domain_names_or_issuers')}
          allowClear
          style={{ width: LAYOUT.fileSearchWidth, maxWidth: '100%' }}
          onSearch={(value) => {
            setKeyword(value);
            setPage(1);
          }}
        />
        <Space wrap>
          <Button loading={list.isFetching} onClick={() => void list.refetch()}>
            {translate('ui.refresh_2')}
          </Button>
          <Button
            type="primary"
            onClick={() => {
              setError('');
              form.resetFields();
              setImporting(true);
            }}
          >
            {translate('ui.import_certificate')}
          </Button>
        </Space>
      </Flex>
      {error && !importing && (
        <Alert
          type="error"
          showIcon
          message={error}
          closable
          onClose={() => setError('')}
        />
      )}
      {list.isError && <Alert type="error" message={list.error.message} />}
      <ContentSizedTable<Certificate>
        className={manage ? 'certificate-management-table' : undefined}
        fillColumn="domains"
        rowKey="id"
        size="small"
        loading={list.isPending}
        dataSource={list.data?.list ?? []}
        footer={
          manage
            ? () => (
                <Flex align="center" gap={SPACING.md} wrap>
                  <Checkbox
                    checked={
                      pageKeys.length > 0 && selectedOnPage === pageKeys.length
                    }
                    indeterminate={
                      selectedOnPage > 0 && selectedOnPage < pageKeys.length
                    }
                    disabled={!pageKeys.length || !!busy}
                    onChange={({ target }) =>
                      setSelection((keys) =>
                        target.checked
                          ? [...new Set([...keys, ...pageKeys])]
                          : keys.filter(
                              (key) => !pageKeys.includes(String(key)),
                            ),
                      )
                    }
                  >
                    {translate('ui.select_all')}
                  </Checkbox>
                  <Select
                    aria-label={translate('ui.batch_operations_type')}
                    value={batchAction}
                    onChange={setAction}
                    style={{ width: 160, maxWidth: '100%' }}
                    options={[
                      ...(manage.onReminder
                        ? [
                            {
                              value: 'alert' as const,
                              label: translate(
                                'ui.certificate_expiry_alert_action',
                              ),
                            },
                          ]
                        : []),
                      { value: 'delete', label: translate('ui.delete_3') },
                    ]}
                  />
                  <Button
                    disabled={!selection.length || !!busy}
                    onClick={runBatch}
                  >
                    {translate('ui.batch_operations_selected')}
                    {selection.length}
                    {translate('ui.item_4')}
                  </Button>
                </Flex>
              )
            : undefined
        }
        rowSelection={
          manage
            ? {
                selectedRowKeys: selection,
                preserveSelectedRowKeys: true,
                onChange: setSelection,
              }
            : undefined
        }
        locale={{
          emptyText: translate(
            'ui.no_certificate_available_to_import_pem_or_to',
          ),
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: list.data?.total ?? 0,
          showSizeChanger: true,
          showTotal: (total) => translate('ui.certificates', total),
          onChange: (next, nextSize) => {
            setPage(nextSize === size ? next : 1);
            setSize(nextSize);
          },
        }}
        columns={[
          {
            title: translate(
              manage ? 'ui.authenticate_domain_name' : 'ui.domain_name',
            ),
            dataIndex: 'domains',
            render: (domains: string[], row) =>
              manage ? (
                <Typography.Link
                  style={{ overflowWrap: 'anywhere' }}
                  onClick={() => setViewId(row.id)}
                >
                  {domains.join('、')}
                </Typography.Link>
              ) : (
                <Typography.Text style={{ overflowWrap: 'anywhere' }}>
                  {domains.join('、')}
                </Typography.Text>
              ),
          },
          {
            title: translate(manage ? 'ui.certificate_brand' : 'ui.issuer'),
            dataIndex: 'issuer',
            render: (issuer: string, row) => {
              const brandName =
                brandLabels[row.brand ?? 'letsencrypt'] ??
                row.brand ??
                "Let's Encrypt";
              return manage && row.canRenew
                ? row.source === 'import' && issuer
                  ? `${brandName} (${issuer})`
                  : brandName
                : issuer;
            },
          },
          ...(manage
            ? [managementColumns[0]]
            : [{ title: translate('ui.altitude'), dataIndex: 'algorithm' }]),
          {
            title: translate('ui.due_date'),
            dataIndex: 'notAfter',
            render: (value: string) => (
              <Space direction="vertical" size={0}>
                <span>{formatTime(value)}</span>
                {new Date(value).getTime() <= Date.now() && (
                  <Tag color="error">{translate('ui.expired_2')}</Tag>
                )}
              </Space>
            ),
          },
          ...(manage
            ? managementColumns.slice(1)
            : [
                {
                  title: translate('ui.location'),
                  width: 70,
                  render: () => translate('ui.local'),
                },
              ]),
          {
            title: translate('ui.actions_2'),
            width: manage ? 330 : 256,
            render: (_, row) => (
              <Space
                className={manage ? 'certificate-row-actions' : undefined}
                size={0}
                wrap
              >
                {!manage && (
                  <Button
                    type="link"
                    size="small"
                    onClick={() => setViewId(row.id)}
                  >
                    {translate('ui.view')}
                  </Button>
                )}
                {manage && (
                  <Button
                    type="link"
                    size="small"
                    disabled={
                      !row.canRenew || (row.source === 'import' && !isAdmin)
                    }
                    onClick={() => setRenewal(row)}
                  >
                    {translate('ui.certificate_renew_action')}
                  </Button>
                )}
                {manage?.onReminder && (
                  <Button
                    type="link"
                    size="small"
                    onClick={() => manage.onReminder?.([row.id])}
                  >
                    {translate('ui.certificate_expiry_alert_action')}
                  </Button>
                )}
                {onDeploy && (
                  <Button
                    type="link"
                    size="small"
                    disabled={!!busy}
                    loading={busy === `deploy-${row.id}`}
                    onClick={() =>
                      void run(`deploy-${row.id}`, async () => {
                        if ((await onDeploy(row.id)) === false) return;
                        void message.success(
                          translate('ui.certificate_deployed'),
                        );
                      })
                    }
                  >
                    {translate('ui.deployment')}
                  </Button>
                )}
                <Button
                  type="link"
                  size="small"
                  disabled={!!busy}
                  onClick={() =>
                    void run(`download-${row.id}`, () =>
                      downloadCertificate(row.id, siteId),
                    )
                  }
                >
                  {translate('ui.download_3')}
                </Button>
                {!manage && (
                  <Button
                    type="link"
                    size="small"
                    disabled={
                      !row.canRenew || (row.source === 'import' && !isAdmin)
                    }
                    onClick={() => setRenewal(row)}
                  >
                    {translate('ui.extension_2')}
                  </Button>
                )}
                <ResourceActions
                  items={pluginActions(row.id, row.domains.join('、'))}
                />
                <Button
                  type="link"
                  size="small"
                  danger
                  disabled={!!busy}
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.remove_certificate'),
                      content: translate(
                        'ui.the_certificate_in_use_for_deployment_cannot_be',
                        row.domains.join('、'),
                      ),
                      okText: translate('ui.delete_3'),
                      okButtonProps: { danger: true },
                      onOk: () => remove([row.id]),
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        title={translate('ui.import_certificate')}
        open={importing}
        width={LAYOUT.databaseModalWidth}
        okText={translate('ui.import_2')}
        confirmLoading={busy === 'import'}
        onOk={() => form.submit()}
        onCancel={() => {
          if (!busy) {
            setImporting(false);
            form.resetFields();
          }
        }}
        destroyOnHidden
      >
        <Form
          form={form}
          layout="vertical"
          preserve={false}
          onFinish={(values) =>
            void run('import', async () => {
              await importCertificate(
                values.certificate.trim(),
                values.privateKey.trim(),
              );
              setImporting(false);
              form.resetFields();
              void message.success(translate('ui.certificate_imported'));
              await client.invalidateQueries({ queryKey: ['certificates'] });
            })
          }
        >
          <Form.Item
            name="certificate"
            label={translate('ui.certificate_chain_pem')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.paste_or_upload_the_certificate_chain'),
              },
            ]}
          >
            <Input.TextArea
              rows={7}
              spellCheck={false}
              style={{ fontFamily: MONO_FONT }}
              placeholder="-----BEGIN CERTIFICATE-----"
            />
          </Form.Item>
          <Upload
            accept=".pem,.crt,.cer"
            showUploadList={false}
            beforeUpload={(file) => upload(file, 'certificate')}
          >
            <Button icon={<UploadOutlined />}>
              {translate('ui.upload_certificate_chain')}
            </Button>
          </Upload>
          <Form.Item
            name="privateKey"
            label={translate('ui.private_key_key')}
            style={{ marginTop: SPACING.lg }}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.paste_or_upload_matching_private_keys'),
              },
            ]}
          >
            <Input.TextArea
              rows={7}
              autoComplete="off"
              spellCheck={false}
              style={{ fontFamily: MONO_FONT }}
              placeholder="-----BEGIN PRIVATE KEY-----"
            />
          </Form.Item>
          <Upload
            accept=".pem,.key"
            showUploadList={false}
            beforeUpload={(file) => upload(file, 'privateKey')}
          >
            <Button icon={<UploadOutlined />}>
              {translate('ui.uploading_private_keys')}
            </Button>
          </Upload>
          {error && (
            <Alert
              style={{ marginTop: SPACING.lg }}
              type="error"
              message={error}
            />
          )}
        </Form>
      </Modal>
      <Modal
        open={!!viewId}
        title={translate('ui.certificate_details')}
        loading={detail.isPending && !!viewId}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setViewId(undefined)}
        footer={
          <Button
            loading={detail.isFetching}
            onClick={() => void detail.refetch()}
          >
            {translate('ui.refresh_2')}
          </Button>
        }
      >
        {detail.isError && (
          <Alert type="error" message={detail.error.message} />
        )}
        {detail.data && (
          <Flex vertical gap={SPACING.lg}>
            <Descriptions
              column={1}
              size="small"
              items={[
                {
                  key: 'domains',
                  label: translate('ui.domain_name'),
                  children: detail.data.domains.join('、'),
                },
                {
                  key: 'algorithm',
                  label: translate('ui.certificate_algorithm'),
                  children: detail.data.algorithm,
                },
                {
                  key: 'issuer',
                  label: translate('ui.issuer'),
                  children: detail.data.issuer,
                },
                {
                  key: 'from',
                  label: translate('ui.time_of_entry_into_force'),
                  children: formatTime(detail.data.notBefore),
                },
                {
                  key: 'until',
                  label: translate('ui.due_date'),
                  children: formatTime(detail.data.notAfter),
                },
                {
                  key: 'source',
                  label: translate('ui.source'),
                  children:
                    detail.data.source === 'letsencrypt'
                      ? (brandLabels[detail.data.brand ?? 'letsencrypt'] ??
                        detail.data.brand ??
                        "Let's Encrypt")
                      : translate('ui.manual_import'),
                },
                {
                  key: 'key',
                  label: translate('ui.private_key'),
                  children: detail.data.keyConfigured
                    ? translate('ui.configured')
                    : translate('ui.unconfigured'),
                },
              ]}
            />
            <Flex justify="space-between" align="center" gap={SPACING.sm}>
              <Typography.Text strong>
                {translate('ui.certificate_contents_pem')}
              </Typography.Text>
              <Button
                size="small"
                onClick={() => {
                  if (copy(detail.data?.certificate ?? ''))
                    void message.success(translate('ui.certificate_copied'));
                  else
                    void message.error(
                      translate('ui.copy_failed_please_copy_manually'),
                    );
                }}
              >
                {translate('ui.copy_certificate')}
              </Button>
            </Flex>
            <Input.TextArea
              aria-label={translate('ui.certificate_contents')}
              readOnly
              rows={8}
              spellCheck={false}
              value={detail.data.certificate}
              style={{ fontFamily: MONO_FONT }}
            />
            {detail.data.privateKey && (
              <>
                <Flex justify="space-between" align="center">
                  <Typography.Text strong>
                    {translate('ui.private_key_content_key')}
                  </Typography.Text>
                  <Button
                    size="small"
                    onClick={() => {
                      if (copy(detail.data?.privateKey ?? ''))
                        void message.success(
                          translate('ui.private_key_copied'),
                        );
                      else
                        void message.error(
                          translate('ui.copy_failed_please_copy_manually'),
                        );
                    }}
                  >
                    {translate('ui.copy_private_keys')}
                  </Button>
                </Flex>
                <Input.TextArea
                  aria-label={translate('ui.private_key_content')}
                  readOnly
                  rows={8}
                  spellCheck={false}
                  value={detail.data.privateKey}
                  style={{ fontFamily: MONO_FONT }}
                />
              </>
            )}
          </Flex>
        )}
      </Modal>
      <Modal
        open={!!renewal}
        title={translate('ui.certificate_renew_title')}
        width={LAYOUT.databaseModalWidth}
        footer={null}
        onCancel={() => setRenewal(undefined)}
        destroyOnHidden
      >
        {renewal && (
          <CertificateRequest
            key={renewal.id}
            renewal={renewal}
            defaultDomains={defaultDomains}
            siteId={siteId}
            onDeploy={onDeploy}
          />
        )}
      </Modal>
    </Flex>
  );
}
