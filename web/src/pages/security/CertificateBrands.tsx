import { useState } from 'react';
import { bi } from '../../i18n';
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
      message.success(
        bi('证书品牌配置已保存', 'Certificate brand settings saved'),
      );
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
      title: bi('证书品牌', 'Brand'),
      dataIndex: 'name',
      width: 150,
      render: (val: string) => <Typography.Text strong>{val}</Typography.Text>,
    },
    {
      title: bi('配置状态', 'Status'),
      dataIndex: 'configured',
      width: 110,
      render: (configured: boolean, row) =>
        !row.requiresEab ? (
          <Tag color="success">{bi('免配置', 'Ready')}</Tag>
        ) : configured ? (
          <Tag color="success">{bi('已配置', 'Configured')}</Tag>
        ) : (
          <Tag color="default">{bi('未配置', 'Not Configured')}</Tag>
        ),
    },
    {
      title: bi('ACME 目录地址', 'ACME Directory URL'),
      dataIndex: 'directoryUrl',
      render: (val: string) => (
        <Typography.Text code style={{ fontSize: 12 }}>
          {val}
        </Typography.Text>
      ),
    },
    {
      title: bi('说明', 'Description'),
      dataIndex: 'description',
      render: (val: string, row) => {
        const localized: Record<string, string> = {
          letsencrypt: bi(
            '免费公共 CA，无需配置 EAB 凭据，默认即可使用。',
            'Free public CA. Works out of the box with no EAB credentials required.',
          ),
          zerossl: bi(
            'ZeroSSL ACME 服务，需在 ZeroSSL 开发者后台生成 EAB KID 与 HMAC Key。',
            'ZeroSSL ACME service. Requires EAB KID and HMAC Key from the ZeroSSL developer console.',
          ),
          litessl: bi(
            'LiteSSL（FreeSSL）ACME 服务，需在控制台获取 EAB KID 与 HMAC Key。',
            'LiteSSL (FreeSSL) ACME service. Requires EAB KID and HMAC Key from the console.',
          ),
          google: bi(
            'Google Trust Services（Public CA）ACME 服务，需通过 Google Cloud 获取 EAB KID 与 HMAC Key。',
            'Google Trust Services (Public CA) ACME service. Requires EAB KID and HMAC Key from Google Cloud.',
          ),
        };
        return (
          <Typography.Text type="secondary">
            {localized[row.id] ?? val}
          </Typography.Text>
        );
      },
    },
    {
      title: bi('更新时间', 'Updated At'),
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
      title: bi('操作', 'Actions'),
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
              {bi('配置 EAB', 'Configure EAB')}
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
            {bi('获取凭据', 'Get Credentials')}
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
        message={bi(
          "Let's Encrypt 默认开箱即用；如需使用 ZeroSSL 或 LiteSSL 签发证书，请先前往对应证书机构后台获取 EAB KID 与 EAB HMAC Key 并在此配置。",
          "Let's Encrypt works out of the box. To issue certificates with ZeroSSL or LiteSSL, obtain an EAB KID and EAB HMAC Key from the CA dashboard and configure them here.",
        )}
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
          {bi('刷新', 'Refresh')}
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
        title={
          editing
            ? bi(
                `配置 ${editing.name} EAB 凭据`,
                `Configure ${editing.name} EAB Credentials`,
              )
            : bi('配置 EAB 凭据', 'Configure EAB Credentials')
        }
        width={LAYOUT.databaseModalWidth}
        onCancel={() => {
          setEditing(null);
          form.resetFields();
        }}
        onOk={() => form.submit()}
        confirmLoading={saveMutation.isPending}
        okText={bi('保存', 'Save')}
        cancelText={bi('取消', 'Cancel')}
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
                    {bi(
                      `前往 ${editing.name} 获取 EAB 凭据`,
                      `Get EAB credentials from ${editing.name}`,
                    )}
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
              <Form.Item label={bi('ACME 地址', 'ACME URL')}>
                <Typography.Text code style={{ fontSize: 12 }}>
                  {editing.directoryUrl}
                </Typography.Text>
              </Form.Item>
              <Form.Item
                name="eabKid"
                label="EAB KID"
                extra={bi(
                  '两项同时留空保存可清空当前配置',
                  'Leave both fields empty and save to clear configuration',
                )}
              >
                <Input
                  placeholder={bi(
                    '输入 EAB Key Identifier (KID)',
                    'Enter EAB Key Identifier (KID)',
                  )}
                />
              </Form.Item>
              <Form.Item name="eabHmac" label="EAB HMAC Key">
                <Input.Password
                  placeholder={bi(
                    '输入 Base64 / Base64URL 格式的 EAB HMAC Key',
                    'Enter Base64 / Base64URL EAB HMAC Key',
                  )}
                />
              </Form.Item>
            </Form>
          </>
        )}
      </Modal>
    </>
  );
}
