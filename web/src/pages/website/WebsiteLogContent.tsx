import { t as translate } from '../../i18n';
import type { ReactNode } from 'react';
import { Alert, theme } from 'antd';
import LogText from '../../components/LogText';
import { SPACING, TERMINAL_COLORS } from '../../styles/tokens';

export default function WebsiteLogContent({
  content,
  loading,
  children,
  dark = true,
  truncated,
  fill = false,
  height = '45dvh',
  downloadPath,
  downloadSize,
}: {
  content?: string;
  loading: boolean;
  children?: ReactNode;
  dark?: boolean;
  truncated?: boolean;
  fill?: boolean;
  height?: string | number;
  downloadPath?: string;
  downloadSize?: number;
}) {
  const { token } = theme.useToken();
  const fillHostStyle = fill
    ? {
        display: 'flex',
        flexDirection: 'column' as const,
        flex: 1,
        minHeight: 0,
        height: '100%',
      }
    : undefined;

  return (
    <>
      {truncated && (
        <Alert
          type="info"
          showIcon
          message={translate('ui.shows_only_the_most_recent_log_and_the')}
        />
      )}
      {content ? (
        <LogText
          hostClassName={fill ? 'website-log-box-fill' : undefined}
          hostStyle={fillHostStyle}
          lockTouch={!fill}
          downloadPath={downloadPath}
          downloadSize={downloadSize}
          aria-busy={loading}
          style={{
            height: fill ? '100%' : height,
            flex: fill ? 1 : undefined,
            minHeight: fill ? 0 : undefined,
            borderRadius: 12,
            background: dark
              ? TERMINAL_COLORS.background
              : token.colorFillAlter,
            color: dark ? TERMINAL_COLORS.foreground : undefined,
            border: `1px solid ${token.colorBorder}`,
            padding: SPACING.md,
            paddingTop: 42,
          }}
        >
          {content}
        </LogText>
      ) : (
        <div
          role="region"
          aria-label={translate('ui.log_contents')}
          aria-busy={loading}
          tabIndex={0}
          className={['panel-scroll-box', fill && 'website-log-box-fill']
            .filter(Boolean)
            .join(' ')}
          style={{
            height: fill ? '100%' : height,
            flex: fill ? 1 : undefined,
            minHeight: fill ? 0 : undefined,
            overflow: 'auto',
            borderRadius: 12,
            background: dark
              ? TERMINAL_COLORS.background
              : token.colorFillAlter,
            color: dark ? TERMINAL_COLORS.foreground : undefined,
            border: `1px solid ${token.colorBorder}`,
            padding: SPACING.md,
          }}
        >
          {children}
        </div>
      )}
    </>
  );
}
