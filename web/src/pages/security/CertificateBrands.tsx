import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Modal,
  Space,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ExternalLink, RotateCw } from 'lucide-react';
import {
  certificateBrands,
  saveCertificateBrand,
  type CertificateBrand,
} from '../../api/certificate';
import ContentSizedTable from '../../components/ContentSizedTable';
import { useAuth } from '../../stores/auth';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

type BrandFormValues = {
  eabKid: string;
  eabHmac: string;
};

export default function CertificateBrands() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const isAdmin = useAuth((s) => s.user?.role === 'admin');
  const [editing, setEditing] = useState<CertificateBrand | null>(null);
  const [form] = Form.useForm<BrandFormValues>();

  const query = useQuery({
    queryKey: ['certificate-brands'],
    queryFn: ({ signal }) => certificateBrands(signal),
  });

  const saveMutation = useMutation({
    mutationFn: async (values: BrandFormValues) => {
      if (!editing) return;
      await saveCertificateBrand(editing.id, {
        eabKid: values.eabKid?.trim() ?? '',
        eabHmac: values.eabHmac?.trim() ?? '',
      });
    },
    onSuccess: async () => {
      message.success('证书品牌配置已保存');
      setEditing(null);
      form.resetFields();
      await queryClient.invalidateQueries({ queryKey: ['certificate-brands'] });
    },
  });

  const openEdit = (brand: CertificateBrand) => {
    setEditing(brand);
    form.setFieldsValue({
      eabKid: brand.eabKid ?? '',
      eabHmac: brand.eabHmac ?? '',
    });
  };

  const columns: ColumnsType<CertificateBrand> = [
    {
      title: '证书品牌',
      dataIndex: 'name',
      width: 150,
      render: (val: string) => <Typography.Text strong>{val}</Typography.Text>,
    },
    {
      title: '配置状态',
      dataIndex: 'configured',
      width: 110,
      render: (configured: boolean, row) =>
        !row.requiresEab ? (
          <Tag color="success">免配置</Tag>
        ) : configured ? (
          <Tag color="success">已配置</Tag>
        ) : (
          <Tag color="default">未配置</Tag>
        ),
    },
    {
      title: 'ACME 目录地址',
      dataIndex: 'directoryUrl',
      render: (val: string) => (
        <Typography.Text code style={{ fontSize: 12 }}>
          {val}
        </Typography.Text>
      ),
    },
    {
      title: '说明',
      dataIndex: 'description',
      render: (val: string) => (
        <Typography.Text type="secondary">{val}</Typography.Text>
      ),
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 164,
      render: (val?: string) =>
        val ? (
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {formatTime(val)}
          </Typography.Text>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 180,
      fixed: 'right',
      render: (_, row) => (
        <Space size={4}>
          {row.requiresEab && (
            <Button
              type="link"
              size="small"
              disabled={!isAdmin}
              onClick={() => openEdit(row)}
            >
              配置 EAB
            </Button>
          )}
          <Button
            type="link"
            size="small"
            href={row.guideUrl}
            target="_blank"
            rel="noopener noreferrer"
            icon={<ExternalLink size={12} />}
            iconPosition="end"
          >
            获取凭据
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: SPACING.md }}
        message="Let's Encrypt 默认开箱即用；如需使用 ZeroSSL 或 LiteSSL 签发证书，请先前往对应证书机构后台获取 EAB KID 与 EAB HMAC Key 并在此配置。"
      />
      <div
        style={{
          display: 'flex',
          justifyContent: 'flex-end',
          marginBottom: SPACING.md,
        }}
      >
        <Button
          icon={<RotateCw size={15} />}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          刷新
        </Button>
      </div>
      <ContentSizedTable<CertificateBrand>
        rowKey="id"
        fillColumn={['description', 'directoryUrl']}
        growColumns={['description', 'directoryUrl']}
        loading={query.isPending}
        dataSource={query.data ?? []}
        columns={columns}
        pagination={false}
      />

      <Modal
        open={Boolean(editing)}
        title={editing ? `配置 ${editing.name} EAB 凭据` : '配置 EAB 凭据'}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => {
          setEditing(null);
          form.resetFields();
        }}
        onOk={() => form.submit()}
        confirmLoading={saveMutation.isPending}
        okText="保存"
        cancelText="取消"
        destroyOnHidden
      >
        {editing && (
          <>
            <Alert
              type="info"
              showIcon
              style={{ marginBottom: 16 }}
              message={
                <Space wrap size={6}>
                  <span>{editing.description}</span>
                  <Typography.Link
                    href={editing.guideUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    前往 {editing.name} 获取 EAB 凭据
                  </Typography.Link>
                </Space>
              }
            />
            <Form<BrandFormValues>
              form={form}
              layout="horizontal"
              labelCol={{ flex: LAYOUT.formLabelWidth }}
              wrapperCol={{ flex: 1 }}
              labelWrap
              colon={false}
              onFinish={(v) => void saveMutation.mutateAsync(v)}
            >
              <Form.Item label="ACME 地址">
                <Typography.Text code style={{ fontSize: 12 }}>
                  {editing.directoryUrl}
                </Typography.Text>
              </Form.Item>
              <Form.Item
                name="eabKid"
                label="EAB KID"
                extra="两项同时留空保存可清空当前配置"
              >
                <Input placeholder="输入 EAB Key Identifier (KID)" />
              </Form.Item>
              <Form.Item name="eabHmac" label="EAB HMAC Key">
                <Input.Password placeholder="输入 Base64 / Base64URL 格式的 EAB HMAC Key" />
              </Form.Item>
            </Form>
          </>
        )}
      </Modal>
    </>
  );
}
