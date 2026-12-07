import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Button } from 'antd';
import { useNavigate } from 'react-router-dom';
import { request } from '../../api/client';
import { withNodeQuery } from '../../utils/nodeUrl';

export default function PhpMyAdminButton({
  serverId,
  database,
}: {
  serverId: string;
  database: string;
}) {
  const [busy, setBusy] = useState(false);
  const { modal, message } = App.useApp();
  const navigate = useNavigate();
  return (
    <Button
      type="link"
      style={{ padding: 0 }}
      loading={busy}
      onClick={async () => {
        // 在点击事件中先创建窗口，避免异步请求完成后被浏览器拦截。
        const manager = window.open('about:blank', '_blank');
        if (!manager) {
          void message.warning(
            translate('ui.allow_pop_ups_for_this_site_and_try'),
          );
          return;
        }
        manager.opener = null;
        setBusy(true);
        try {
          const state = await request<{
            installed: boolean;
            phpAvailable: boolean;
            phpVersion: string;
            reason: string;
          }>('/api/phpmyadmin/status');
          if (!state.installed || !state.phpAvailable) {
            manager.close();
            modal.confirm({
              title: !state.phpAvailable
                ? translate('ui.phpmyadmin_requires_php_environment')
                : translate('ui.install_phpmyadmin'),
              content: !state.phpAvailable
                ? state.reason
                : translate(
                    'ui.please_install_phpmyadmin_at_the_application_store_where',
                  ),
              okText: translate('ui.go_to_the_app_store'),
              cancelText: translate('ui.cancel_2'),
              onOk: () =>
                navigate(
                  `/apps?install=${state.phpAvailable ? 'phpmyadmin' : `php-${state.phpVersion || '8.3'}`}`,
                ),
            });
            return;
          }
          const result = await request<{ url: string }>(
            '/api/phpmyadmin/open',
            {
              method: 'POST',
              data: { serverId, database },
            },
          );
          manager.location.replace(withNodeQuery(result.url));
        } catch {
          // 请求错误已由统一接口提示，关闭尚未加载内容的窗口。
          manager.close();
        } finally {
          setBusy(false);
        }
      }}
    >
      {translate('ui.management_2')}
    </Button>
  );
}
