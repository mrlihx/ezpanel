import { GithubOutlined } from '@ant-design/icons';
import { App, Tooltip } from 'antd';
import copy from 'copy-to-clipboard';
import { Copy } from 'lucide-react';
import type { PanelStatus } from '../api/sysinfo';
import { bi, t } from '../i18n';
import './PanelFooter.css';

const repository = 'https://github.com/mrlihx/ezpanel';

type Props = {
  status?: PanelStatus;
  bottomPadding?: number;
  onCheckForUpdates?: () => void;
};

export default function PanelFooter({
  status,
  bottomPadding,
  onCheckForUpdates,
}: Props) {
  const { message } = App.useApp();
  const ip = status?.publicIp;
  const version = status?.panelVersion;
  const development = version?.endsWith('-dev');
  const guide = `https://mrlihx.github.io/ezpanel/${bi('guide/', 'en/guide/')}`;

  return (
    <footer className="panel-footer" style={{ paddingBottom: bottomPadding }}>
      <div className="panel-footer__inner">
        <div className="panel-footer__identity">
          <span className="panel-footer__brand">
            EzPanel
            {version && (
              <span
                className="panel-footer__version"
                title={development ? `v${version}` : undefined}
              >
                {development
                  ? bi('开发版', 'Development build')
                  : `v${version}`}
              </span>
            )}
          </span>
          {ip && (
            <Tooltip title={t('ui.click_to_copy_extranet_ip')}>
              <button
                type="button"
                className="panel-footer__ip"
                onClick={async () => {
                  const copied = navigator.clipboard?.writeText
                    ? await navigator.clipboard.writeText(ip).then(
                        () => true,
                        () => copy(ip),
                      )
                    : copy(ip);
                  if (copied)
                    void message.success(t('ui.public_ip_copied', ip));
                  else void message.info(t('ui.public_ip', ip));
                }}
              >
                <span className="panel-footer__ip-label">IP</span>
                <span className="panel-footer__ip-value">{ip}</span>
                <Copy size={13} aria-hidden="true" />
              </button>
            </Tooltip>
          )}
        </div>

        <div className="panel-footer__actions">
          <a
            href={status?.repoUrl || repository}
            target="_blank"
            rel="noreferrer"
          >
            <GithubOutlined aria-hidden="true" />
            GitHub
          </a>
          <a href={guide} target="_blank" rel="noreferrer">
            {bi('使用手册', 'User guide')}
          </a>
          {onCheckForUpdates && (
            <button
              type="button"
              className="panel-footer__update"
              data-available={status?.hasUpdate || undefined}
              onClick={onCheckForUpdates}
            >
              {status?.hasUpdate
                ? t('ui.new_edition_found_v', status.latestVersion)
                : t('ui.check_for_updates')}
            </button>
          )}
        </div>
      </div>
    </footer>
  );
}
