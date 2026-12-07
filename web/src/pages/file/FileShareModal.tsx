import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useEffect, useState } from 'react';
import {
  App,
  Alert,
  Button,
  Descriptions,
  Form,
  Input,
  Modal,
  Pagination,
  Popconfirm,
  Popover,
  QRCode,
  Radio,
  Skeleton,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Copy, Folder, FileText, QrCode } from 'lucide-react';
import {
  createFileShare,
  deleteFileShare,
  getFileShare,
  listFileShares,
  type FileEntry,
  type FileShare,
} from '../../api/file';
import { formatTime } from '../../utils/format';
import { getActiveNodeOrigin } from '../../stores/node';

function generateRandomCode(length = 4) {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789';
  const bytes = crypto.getRandomValues(new Uint8Array(length));
  return Array.from(bytes, (b) => chars[b % chars.length]).join('');
}

function fallbackCopyText(text: string): boolean {
  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.setAttribute('readonly', '');
  textarea.style.position = 'fixed';
  textarea.style.top = '-9999px';
  textarea.style.left = '-9999px';
  textarea.style.opacity = '0';
  document.body.appendChild(textarea);
  textarea.focus();
  textarea.select();
  textarea.setSelectionRange(0, text.length);
  let copied = false;
  try {
    copied = document.execCommand('copy');
  } catch {
    copied = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return copied;
}

function baseName(path: string) {
  const trimmed = path.replace(/\/+$/, '');
  const idx = trimmed.lastIndexOf('/');
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
}

export default function FileShareModal({
  open,
  mode,
  targetPath,
  targetName,
  onClose,
}: {
  open: boolean;
  mode: 'list' | 'create' | 'detail';
  targetPath?: string;
  targetName?: string;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<{
    name: string;
    expireDays: number;
    code: string;
  }>();
  const [creating, setCreating] = useState(false);
  const [page, setPage] = useState(1);
  const [closingToken, setClosingToken] = useState<string | null>(null);
  const [detailState, setDetailState] = useState<{
    share: FileShare;
    openedAt: number;
  } | null>(null);
  const directOpen = open && mode === 'detail';
  const closeDetail = () => {
    setDetailState(null);
    if (directOpen) {
      setPage(1);
      onClose();
    }
  };
  const openDetail = (share: FileShare) =>
    setDetailState({ share, openedAt: Date.now() });

  const sharesQuery = useQuery({
    queryKey: ['file-shares', targetPath, page, mode],
    enabled: open && (mode === 'list' || directOpen),
    queryFn: ({ signal }) =>
      listFileShares(page, targetPath, signal, directOpen),
    refetchOnWindowFocus: false,
  });

  const selectedShare = directOpen
    ? sharesQuery.data?.list[0]
    : detailState?.share;
  const detailQuery = useQuery({
    queryKey: ['file-share-detail', selectedShare?.token],
    enabled: Boolean(selectedShare?.hasCode && !selectedShare.code),
    queryFn: ({ signal }) => getFileShare(selectedShare!.token, signal),
    gcTime: 0,
  });
  const detailShare = detailQuery.data ?? selectedShare;
  const detailLoading =
    Boolean(directOpen && sharesQuery.isPending) || detailQuery.isLoading;
  const detailError =
    (directOpen ? sharesQuery.error : null) ?? detailQuery.error;

  useEffect(() => {
    if (open && mode === 'create') {
      form.setFieldsValue({
        name: targetName || (targetPath ? baseName(targetPath) : ''),
        expireDays: 7,
        code: '',
      });
    }
  }, [open, mode, targetPath, targetName, form]);

  const buildShareUrl = (token: string) =>
    `${getActiveNodeOrigin()}/share/${token}`;

  const copyText = async (
    text: string,
    label = translate('ui.share_the_outer_chain'),
  ) => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        message.success(translate('ui.copyed_2', label));
        return;
      }
    } catch {
      // Fallback to execCommand copy below (e.g. non-HTTPS HTTP LAN origins).
    }
    if (fallbackCopyText(text)) {
      message.success(translate('ui.copyed_2', label));
    } else {
      message.warning(translate('ui.copy_failed_please_copy_manually'));
    }
  };

  const handleCreate = async (values: {
    name: string;
    expireDays: number;
    code?: string;
  }) => {
    if (!targetPath) return;
    setCreating(true);
    try {
      const created = await createFileShare({
        path: targetPath,
        name: values.name.trim(),
        expireDays: values.expireDays,
        code: values.code?.trim() || '',
      });
      void queryClient.invalidateQueries({ queryKey: ['files'] });
      await queryClient.invalidateQueries({ queryKey: ['file-shares'] });
      message.success(translate('ui.share_out_chain_created'));
      onClose();
      openDetail(created);
    } finally {
      setCreating(false);
    }
  };

  const handleDelete = async (token: string) => {
    setClosingToken(token);
    try {
      const { filePath, shared } = await deleteFileShare(token);
      const fileQueries = {
        queryKey: ['files'],
        predicate: ({ queryKey }: { queryKey: readonly unknown[] }) =>
          typeof queryKey[1] === 'string' && queryKey[1].startsWith('/'),
      };
      await queryClient.cancelQueries(fileQueries);
      queryClient.setQueriesData<{ list: FileEntry[] }>(fileQueries, (data) => {
        if (!data?.list.some((entry) => entry.path === filePath)) return data;
        return {
          ...data,
          list: data.list.map((entry) =>
            entry.path === filePath ? { ...entry, shared } : entry,
          ),
        };
      });
      message.success(translate('ui.closed_sharing_outer_chain'));
      if (detailShare?.token === token) {
        closeDetail();
      }
      await removeCachedRows<FileShare>(
        queryClient,
        ['file-shares'],
        (row) => row.token === token,
      );
    } finally {
      setClosingToken(null);
    }
  };

  const detailUrl = detailShare ? buildShareUrl(detailShare.token) : '';

  return (
    <>
      <Modal
        open={open && mode === 'create'}
        title={translate('ui.share_file')}
        width={520}
        onCancel={onClose}
        onOk={() => form.submit()}
        okText={translate('ui.create_share')}
        cancelText={translate('ui.cancel_2')}
        confirmLoading={creating}
        destroyOnClose
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          style={{ marginTop: 16 }}
          onFinish={(values) => void handleCreate(values)}
        >
          <Form.Item
            name="name"
            label={translate('ui.share_name')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_a_shared_name'),
              },
            ]}
          >
            <Input
              maxLength={255}
              placeholder={translate('ui.please_enter_a_shared_name')}
            />
          </Form.Item>
          <Form.Item name="expireDays" label={translate('ui.valid_period')}>
            <Radio.Group
              options={[
                { label: translate('ui.1_day'), value: 1 },
                { label: translate('ui.last_7_days'), value: 7 },
                { label: translate('ui.permanent'), value: 0 },
              ]}
            />
          </Form.Item>
          <Form.Item label={translate('ui.rip_code')}>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item name="code" noStyle>
                <Input
                  maxLength={32}
                  placeholder={translate(
                    'ui.leave_empty_without_setting_password',
                  )}
                />
              </Form.Item>
              <Button
                onClick={() =>
                  form.setFieldValue('code', generateRandomCode(4))
                }
              >
                {translate('ui.random')}
              </Button>
            </Space.Compact>
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={open && mode === 'list'}
        title={
          targetPath
            ? translate(
                'ui.management_sharing_2',
                targetName ?? baseName(targetPath),
              )
            : translate('ui.share_list')
        }
        width={780}
        onCancel={onClose}
        footer={[
          <Button key="close" type="primary" onClick={onClose}>
            {translate('ui.close_2')}
          </Button>,
        ]}
      >
        {sharesQuery.error && (
          <Alert type="error" showIcon message={sharesQuery.error.message} />
        )}
        <Table<FileShare>
          size="small"
          rowKey="token"
          loading={sharesQuery.isLoading}
          dataSource={sharesQuery.data?.list ?? []}
          pagination={{
            current: page,
            pageSize: 8,
            total: sharesQuery.data?.total ?? 0,
            showSizeChanger: false,
            onChange: setPage,
          }}
          locale={{ emptyText: translate('ui.no_shared_records') }}
          columns={[
            {
              title: translate('ui.share_name'),
              dataIndex: 'name',
              ellipsis: true,
              render: (name: string, row) => (
                <Space size={6}>
                  {row.isDir ? (
                    <Folder size={14} strokeWidth={1.9} />
                  ) : (
                    <FileText size={14} strokeWidth={1.9} />
                  )}
                  <Typography.Text strong>
                    {name || row.fileName}
                  </Typography.Text>
                </Space>
              ),
            },
            {
              title: translate('ui.file_address'),
              dataIndex: 'filePath',
              ellipsis: true,
              render: (filePath: string) => (
                <Typography.Text type="secondary" title={filePath}>
                  {filePath}
                </Typography.Text>
              ),
            },
            {
              title: translate('ui.valid_period'),
              dataIndex: 'expiresAt',
              width: 155,
              render: (exp: string | null, row) => {
                if (row.needsRecreate) {
                  return (
                    <Typography.Text type="warning">
                      {translate('ui.recreate_required')}
                    </Typography.Text>
                  );
                }
                if (!exp) {
                  return (
                    <Typography.Text type="secondary">
                      {translate('ui.never_expires')}
                    </Typography.Text>
                  );
                }
                const expired = new Date(exp).getTime() < Date.now();
                return (
                  <Typography.Text type={expired ? 'danger' : undefined}>
                    {formatTime(exp)}
                  </Typography.Text>
                );
              },
            },
            {
              title: translate('ui.actions_2'),
              width: 120,
              render: (_, row) => (
                <Space size={4}>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => openDetail(row)}
                  >
                    {translate('ui.details_2')}
                  </Button>
                  <Popconfirm
                    title={translate(
                      'ui.confirming_the_closing_of_this_sharing_exterior',
                    )}
                    okText={translate('ui.close_2')}
                    cancelText={translate('ui.cancel_2')}
                    onConfirm={() => void handleDelete(row.token)}
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      loading={closingToken === row.token}
                    >
                      {translate('ui.close_2')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        open={directOpen || Boolean(selectedShare)}
        title={translate('ui.share_details')}
        width={560}
        zIndex={1100}
        onCancel={closeDetail}
        footer={[
          <Button key="cancel" onClick={closeDetail}>
            {translate('ui.cancel_2')}
          </Button>,
          <Popconfirm
            key="delete"
            zIndex={1200}
            title={translate(
              'ui.confirming_the_closing_of_this_sharing_exterior',
            )}
            description={translate(
              'ui.the_link_will_expire_immediately_after_closing',
            )}
            okText={translate('ui.confirm_close')}
            cancelText={translate('ui.cancel_2')}
            onConfirm={() => {
              if (detailShare) void handleDelete(detailShare.token);
            }}
          >
            <Button
              danger
              type="primary"
              disabled={!detailShare}
              loading={Boolean(
                detailShare && closingToken === detailShare.token,
              )}
            >
              {translate('ui.disable_public_share')}
            </Button>
          </Popconfirm>,
        ]}
      >
        {detailError && (
          <Alert type="error" showIcon message={detailError.message} />
        )}
        {detailLoading && <Skeleton active />}
        {directOpen && (sharesQuery.data?.total ?? 0) > 1 && (
          <Pagination
            size="small"
            current={page}
            pageSize={1}
            total={sharesQuery.data?.total}
            showSizeChanger={false}
            onChange={setPage}
          />
        )}
        {directOpen && !detailLoading && !detailError && !detailShare && (
          <Typography.Text type="secondary">
            {translate('ui.no_shared_records')}
          </Typography.Text>
        )}
        {detailShare && !detailLoading && (
          <Descriptions
            column={1}
            bordered
            size="small"
            style={{ marginTop: 12 }}
            labelStyle={{ width: 96 }}
          >
            <Descriptions.Item label={translate('ui.share_name')}>
              <Space size={6}>
                {detailShare.isDir ? (
                  <Folder size={14} strokeWidth={1.9} />
                ) : (
                  <FileText size={14} strokeWidth={1.9} />
                )}
                <span>{detailShare.name || detailShare.fileName}</span>
              </Space>
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.share_the_outer_chain')}>
              <Space.Compact style={{ width: '100%' }}>
                <Input value={detailUrl} readOnly />
                <Button
                  icon={<Copy size={14} />}
                  onClick={() =>
                    void copyText(
                      detailShare.code
                        ? t('ui.access_code', detailUrl, detailShare.code)
                        : detailUrl,
                    )
                  }
                >
                  {translate('ui.copy_2')}
                </Button>
                <Popover
                  placement="top"
                  trigger="hover"
                  zIndex={1200}
                  content={<QRCode value={detailUrl} bordered={false} />}
                >
                  <Button icon={<QrCode size={14} />}>
                    {translate('ui.two_dimensional_code')}
                  </Button>
                </Popover>
              </Space.Compact>
            </Descriptions.Item>
            <Descriptions.Item label={translate('ui.expiry_time')}>
              {detailShare.expiresAt ? (
                <Typography.Text
                  type={
                    new Date(detailShare.expiresAt).getTime() <
                    (detailState?.openedAt ?? 0)
                      ? 'danger'
                      : undefined
                  }
                >
                  {formatTime(detailShare.expiresAt)}
                </Typography.Text>
              ) : (
                <Typography.Text type="secondary">
                  {translate('ui.never_expires')}
                </Typography.Text>
              )}
            </Descriptions.Item>
            {detailShare.hasCode && (
              <Descriptions.Item label={translate('ui.rip_code')}>
                {detailShare.code ? (
                  <Tag color="blue" style={{ margin: 0 }}>
                    {detailShare.code}
                  </Tag>
                ) : (
                  <Typography.Text type="secondary">
                    {translate('ui.share_legacy_code_unavailable')}
                  </Typography.Text>
                )}
              </Descriptions.Item>
            )}
          </Descriptions>
        )}
      </Modal>
    </>
  );
}
