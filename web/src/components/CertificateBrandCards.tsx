import { Tag, Typography, theme } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { ShieldCheck } from 'lucide-react';
import { Link } from 'react-router-dom';
import { certificateBrands, type CertificateBrandId } from '../api/certificate';
import { bi } from '../i18n';

export const FALLBACK_CERTIFICATE_BRANDS: Array<{
  id: CertificateBrandId;
  name: string;
  configured: boolean;
  requiresEab: boolean;
}> = [
  {
    id: 'letsencrypt',
    name: "Let's Encrypt",
    configured: true,
    requiresEab: false,
  },
  {
    id: 'zerossl',
    name: 'ZeroSSL',
    configured: false,
    requiresEab: true,
  },
  {
    id: 'litessl',
    name: 'LiteSSL',
    configured: false,
    requiresEab: true,
  },
  {
    id: 'google',
    name: 'Google Trust Services',
    configured: false,
    requiresEab: true,
  },
];

export default function CertificateBrandCards({
  value = 'letsencrypt',
  onChange,
  disabled = false,
  onNavigateBrands,
}: {
  value?: CertificateBrandId;
  onChange?: (next: CertificateBrandId) => void;
  disabled?: boolean;
  onNavigateBrands?: () => void;
}) {
  const { token } = theme.useToken();
  const brandsQuery = useQuery({
    queryKey: ['certificate-brands'],
    queryFn: ({ signal }) => certificateBrands(signal),
  });

  const brands = brandsQuery.data ?? FALLBACK_CERTIFICATE_BRANDS;
  const selectedMeta = brands.find((b) => b.id === value);

  return (
    <div>
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
          gap: 10,
        }}
      >
        {brands.map((item) => {
          const active = value === item.id;
          const available = item.configured;
          return (
            <div
              key={item.id}
              role="button"
              tabIndex={disabled ? -1 : 0}
              onClick={() => {
                if (!disabled) onChange?.(item.id);
              }}
              onKeyDown={(e) => {
                if (!disabled && (e.key === 'Enter' || e.key === ' ')) {
                  e.preventDefault();
                  onChange?.(item.id);
                }
              }}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 12,
                padding: '10px 14px',
                borderRadius: 12,
                cursor: disabled ? 'not-allowed' : 'pointer',
                border: `1.5px solid ${active ? token.colorPrimary : token.colorBorderSecondary}`,
                background: active
                  ? token.colorPrimaryBg
                  : available
                    ? token.colorBgContainer
                    : token.colorFillAlter,
                boxShadow: active
                  ? `0 0 0 3px ${token.colorPrimaryBgHover}`
                  : undefined,
                opacity: disabled ? 0.65 : available || active ? 1 : 0.72,
                transition: 'all 0.16s ease',
              }}
            >
              <div
                style={{
                  width: 32,
                  height: 32,
                  borderRadius: 9,
                  background: available
                    ? token.colorPrimary
                    : token.colorTextQuaternary,
                  color: '#fff',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  flexShrink: 0,
                }}
              >
                <ShieldCheck size={17} />
              </div>
              <div style={{ minWidth: 0, flex: 1 }}>
                <div
                  style={{
                    fontWeight: 600,
                    fontSize: 13.5,
                    lineHeight: 1.3,
                    color: available
                      ? token.colorText
                      : token.colorTextSecondary,
                  }}
                >
                  {item.name}
                </div>
                <Typography.Text
                  type="secondary"
                  style={{ fontSize: 12, lineHeight: 1.4 }}
                >
                  {available
                    ? bi('可申请', 'Available')
                    : bi('未配置 EAB，暂不可选', 'EAB not configured')}
                </Typography.Text>
              </div>
              {!available && (
                <Tag color="default" style={{ marginInlineEnd: 0 }}>
                  {bi('未配置', 'Not Configured')}
                </Tag>
              )}
            </div>
          );
        })}
      </div>
      {selectedMeta?.requiresEab && !selectedMeta.configured && (
        <div style={{ marginTop: 8 }}>
          <Typography.Text type="warning" style={{ fontSize: 12 }}>
            {bi(
              `尚未配置 ${selectedMeta.name} 的 EAB 凭据，请先前往 `,
              `EAB credentials for ${selectedMeta.name} are not configured. Go to `,
            )}
            <Link to="/domains/certificates/brands" onClick={onNavigateBrands}>
              {bi(
                '域名证书 → SSL 证书 → 证书品牌',
                'Domains & SSL → SSL Certificates → Certificate Brands',
              )}
            </Link>
            {bi(' 完成配置。', ' to configure them.')}
          </Typography.Text>
        </div>
      )}
    </div>
  );
}
