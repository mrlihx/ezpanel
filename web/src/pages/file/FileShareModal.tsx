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
  Popconfirm,
  Popover,
  QRCode,
  Radio,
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
  listFileShares,
  type FileShare,
} from '../../api/file';
import { formatTime } from '../../utils/format';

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
  mode: 'list' | 'create';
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
  const detailShare = detailState?.share ?? null;
  const openDetail = (share: FileShare) =>
    setDetailState({ share, openedAt: Date.now() });

  const sharesQuery = useQuery({
    queryKey: ['file-shares', targetPath, page],
    enabled: open && mode === 'list',
    queryFn: ({ signal }) => listFileShares(page, targetPath, signal),
    refetchOnWindowFocus: false,
  });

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
    `${window.location.origin}/share/${token}`;

  const copyText = async (text: string, label = '分享外链') => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        message.success(`已复制${label}`);
        return;
      }
    } catch {
      // Fallback to execCommand copy below (e.g. non-HTTPS HTTP LAN origins).
    }
    if (fallbackCopyText(text)) {
      message.success(`已复制${label}`);
    } else {
      message.warning('复制失败，请手动复制');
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
      message.success('分享外链已创建');
      onClose();
      openDetail(created);
    } finally {
      setCreating(false);
    }
  };

  const handleDelete = async (token: string) => {
    setClosingToken(token);
    try {
      await deleteFileShare(token);
      message.success('已关闭分享外链');
      if (detailShare?.token === token) {
        setDetailState(null);
      }
      await removeCachedRows<FileShare>(
        queryClient,
        ['file-shares'],
        (row) => row.token === token,
      );
      void queryClient.invalidateQueries({
        queryKey: ['files'],
        refetchType: 'none',
      });
    } finally {
      setClosingToken(null);
    }
  };

  const detailUrl = detailShare ? buildShareUrl(detailShare.token) : '';

  return (
    <>
      <Modal
        open={open && mode === 'create'}
        title="分享文件"
        width={520}
        onCancel={onClose}
        onOk={() => form.submit()}
        okText="创建分享"
        cancelText="取消"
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
            label="分享名称"
            rules={[
              { required: true, whitespace: true, message: '请输入分享名称' },
            ]}
          >
            <Input maxLength={255} placeholder="请输入分享名称" />
          </Form.Item>
          <Form.Item name="expireDays" label="有效期">
            <Radio.Group
              options={[
                { label: '1天', value: 1 },
                { label: '7天', value: 7 },
                { label: '永久', value: 0 },
              ]}
            />
          </Form.Item>
          <Form.Item label="提取码">
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item name="code" noStyle>
                <Input maxLength={32} placeholder="留空则不设置密码" />
              </Form.Item>
              <Button
                onClick={() =>
                  form.setFieldValue('code', generateRandomCode(4))
                }
              >
                随机
              </Button>
            </Space.Compact>
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={open && mode === 'list'}
        title={
          targetPath
            ? `管理分享 · ${targetName ?? baseName(targetPath)}`
            : '分享列表'
        }
        width={780}
        onCancel={onClose}
        footer={[
          <Button key="close" type="primary" onClick={onClose}>
            关闭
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
          locale={{ emptyText: '暂无分享记录' }}
          columns={[
            {
              title: '分享名称',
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
              title: '文件地址',
              dataIndex: 'filePath',
              ellipsis: true,
              render: (filePath: string) => (
                <Typography.Text type="secondary" title={filePath}>
                  {filePath}
                </Typography.Text>
              ),
            },
            {
              title: '有效期',
              dataIndex: 'expiresAt',
              width: 155,
              render: (exp: string | null, row) => {
                if (row.needsRecreate) {
                  return (
                    <Typography.Text type="warning">需重新创建</Typography.Text>
                  );
                }
                if (!exp) {
                  return (
                    <Typography.Text type="secondary">永久有效</Typography.Text>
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
              title: '操作',
              width: 120,
              render: (_, row) => (
                <Space size={4}>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => openDetail(row)}
                  >
                    详情
                  </Button>
                  <Popconfirm
                    title="确认关闭此分享外链？"
                    okText="关闭"
                    cancelText="取消"
                    onConfirm={() => void handleDelete(row.token)}
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      loading={closingToken === row.token}
                    >
                      关闭
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        open={Boolean(detailShare)}
        title="分享详情"
        width={560}
        zIndex={1100}
        onCancel={() => setDetailState(null)}
        footer={[
          <Button key="cancel" onClick={() => setDetailState(null)}>
            取消
          </Button>,
          <Popconfirm
            key="delete"
            zIndex={1200}
            title="确认关闭此分享外链？"
            description="关闭后该链接将立即失效。"
            okText="确认关闭"
            cancelText="取消"
            onConfirm={() => {
              if (detailShare) void handleDelete(detailShare.token);
            }}
          >
            <Button
              danger
              type="primary"
              loading={Boolean(
                detailShare && closingToken === detailShare.token,
              )}
            >
              关闭分享外链
            </Button>
          </Popconfirm>,
        ]}
      >
        {detailShare && (
          <Descriptions
            column={1}
            bordered
            size="small"
            style={{ marginTop: 12 }}
            labelStyle={{ width: 96 }}
          >
            <Descriptions.Item label="分享名称">
              <Space size={6}>
                {detailShare.isDir ? (
                  <Folder size={14} strokeWidth={1.9} />
                ) : (
                  <FileText size={14} strokeWidth={1.9} />
                )}
                <span>{detailShare.name || detailShare.fileName}</span>
              </Space>
            </Descriptions.Item>
            <Descriptions.Item label="分享外链">
              <Space.Compact style={{ width: '100%' }}>
                <Input value={detailUrl} readOnly />
                <Button
                  icon={<Copy size={14} />}
                  onClick={() =>
                    void copyText(
                      detailShare.code
                        ? `${detailUrl} 提取码: ${detailShare.code}`
                        : detailUrl,
                    )
                  }
                >
                  复制
                </Button>
                <Popover
                  placement="top"
                  trigger="hover"
                  zIndex={1200}
                  content={<QRCode value={detailUrl} bordered={false} />}
                >
                  <Button icon={<QrCode size={14} />}>二维码</Button>
                </Popover>
              </Space.Compact>
            </Descriptions.Item>
            <Descriptions.Item label="过期时间">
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
                <Typography.Text type="secondary">永久有效</Typography.Text>
              )}
            </Descriptions.Item>
            {detailShare.hasCode && (
              <Descriptions.Item label="提取码">
                {detailShare.code ? (
                  <Tag color="blue" style={{ margin: 0 }}>
                    {detailShare.code}
                  </Tag>
                ) : (
                  <Typography.Text type="secondary">
                    已设置，仅在创建时显示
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
